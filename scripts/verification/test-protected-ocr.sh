#!/usr/bin/env bash
set +x
set -euo pipefail

script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
repo_root=$(cd -- "$script_dir/../.." && pwd)
cd "$repo_root"

OCR_CONFORMANCE_UID=$(id -u)
OCR_CONFORMANCE_GID=$(id -g)
if [[ "$OCR_CONFORMANCE_UID" == 0 ]]; then
    printf 'Run the isolated OCR conformance test as a non-root user.\n' >&2
    exit 1
fi
export OCR_CONFORMANCE_UID OCR_CONFORMANCE_GID

for file in apps/control-plane/.env apps/control-plane/.env.testing; do
    if [[ -s "$file" ]]; then
        printf 'Refusing to load %s in the isolated test.\n' "$file" >&2
        exit 1
    fi
done

OCR_CONFORMANCE_APP_KEY="base64:$(openssl rand -base64 32)"
OCR_CONFORMANCE_DB_PASSWORD=$(openssl rand -hex 32)
export OCR_CONFORMANCE_APP_KEY OCR_CONFORMANCE_DB_PASSWORD

export OCR_CONFORMANCE_SCRATCH
OCR_CONFORMANCE_SCRATCH=$(mktemp -d "${TMPDIR:-/tmp}/envai-ocr-conformance.XXXXXXXX")
project="envai-ocr-conformance-${OCR_CONFORMANCE_SCRATCH##*.}"
project=${project,,}
stack="${COMPOSE:-docker compose} --env-file /dev/null -p $project -f $repo_root/scripts/verification/protected-ocr.compose.yaml"

cleanup() {
    local status=$?
    trap - EXIT
    $stack down --volumes --remove-orphans || status=1
    rm -rf -- "$OCR_CONFORMANCE_SCRATCH" || status=1
    exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

mkdir -p "$OCR_CONFORMANCE_SCRATCH"/{coverage,go-tmp,storage/framework/views}

make go COMPOSE="$stack" ARGS='build -cover -coverpkg=./tests/protectedocr -o /conformance/accept-turn ./tests/protectedocr'
$stack up -d --wait --wait-timeout 90 --pull never --no-build pgsql redis docx-renderer

renderer_version=$($stack exec -T docx-renderer curl -fsS http://127.0.0.1:3000/version)
if [[ "$renderer_version" != "9.13.0" ]]; then
    printf 'Unexpected renderer version: %s\n' "$renderer_version" >&2
    exit 1
fi
printf 'renderer_version=%s\n' "$renderer_version"

run="$stack run -T --rm --no-deps --pull never"
for case_name in pdf docx direct mixed; do
    database="ocr_conformance_${case_name}"
    $stack exec -T -e PGPASSWORD="$OCR_CONFORMANCE_DB_PASSWORD" pgsql \
        psql -h 127.0.0.1 -U ocr_fixture -d ocr_conformance -v ON_ERROR_STOP=1 \
        -c "CREATE DATABASE $database"
    case_run="$run -e DB_DATABASE=$database"
    make migrate DC="$case_run" ARGS='--force --quiet'
    make test-laravel DC="$case_run" ARGS="tests/Integration/ProtectedOcrConformanceTest.php --group=ocr-${case_name}"
    rm -rf -- "$OCR_CONFORMANCE_SCRATCH/storage"
    mkdir -p "$OCR_CONFORMANCE_SCRATCH/storage/framework/views"
done
make migrate DC="$run" ARGS='--force --quiet'
make test-laravel DC="$run" ARGS='tests/Feature/Http/Actions/v1/ChatAttachment/ResolveChatAttachmentDirectTextTest.php'
make test-laravel DC="$run" ARGS='tests/Unit/Contracts/OpenApiContractTest.php'
make go COMPOSE="$stack" ARGS='test -count=1 -cover ./internal/protectedocrformal'
make go COMPOSE="$stack" ARGS='test -count=1 -run Protected ./internal/chat ./internal/gateway'
make go COMPOSE="$stack" ARGS='test -count=1 -run DirectText ./internal/chat ./internal/gateway ./internal/attachments'
make go COMPOSE="$stack" ARGS='tool covdata percent -i=/conformance/coverage'
