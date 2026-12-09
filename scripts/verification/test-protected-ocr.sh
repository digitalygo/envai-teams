#!/usr/bin/env bash
set +x
set -euo pipefail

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
stack="$COMPOSE --env-file /dev/null -p $project -f scripts/verification/protected-ocr.compose.yaml"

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
$stack up -d --wait --wait-timeout 60 --pull never --no-build pgsql redis
run="$stack run -T --rm --no-deps --pull never"
make migrate DC="$run" ARGS='--force --quiet'
make test-laravel DC="$run" ARGS='tests/Integration/ProtectedOcrConformanceTest.php'
make test-laravel DC="$run" ARGS='tests/Feature/Http/Actions/v1/ChatAttachment/ResolveChatAttachmentDirectTextTest.php'
make test-laravel DC="$run" ARGS='tests/Unit/Contracts/OpenApiContractTest.php'
make go COMPOSE="$stack" ARGS='test -count=1 -cover ./internal/protectedocrformal'
make go COMPOSE="$stack" ARGS='test -count=1 -run Protected ./internal/chat ./internal/gateway'
make go COMPOSE="$stack" ARGS='test -count=1 -run DirectText ./internal/chat ./internal/gateway ./internal/attachments'
make go COMPOSE="$stack" ARGS='tool covdata percent -i=/conformance/coverage'
