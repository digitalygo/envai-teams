#!/usr/bin/env bash
set +x
set -euo pipefail

OCR_CONFORMANCE_UID=$(id -u)
OCR_CONFORMANCE_GID=$(id -g)
if [[ "$OCR_CONFORMANCE_UID" == 0 ]]; then
    printf 'Run the isolated DOCX PDF rendering check as a non-root user.\n' >&2
    exit 1
fi
export OCR_CONFORMANCE_UID OCR_CONFORMANCE_GID

for file in apps/control-plane/.env apps/control-plane/.env.testing; do
    if [[ -s "$file" ]]; then
        printf 'Refusing to load %s in the isolated test.\n' "$file" >&2
        exit 1
    fi
done

if [[ -n "${COMPOSE:-}" ]]; then
    compose_command=($COMPOSE)
elif command -v podman >/dev/null 2>&1; then
    compose_command=(podman compose)
else
    compose_command=(docker compose)
fi

pinned_image="gotenberg/gotenberg:9.13.0-libreoffice@sha256:a38a3414a8b22b78eb8f912a6160907907a6c9fd66db0bd2c0295089b469d33a"
if [[ "${compose_command[*]}" == *podman* ]]; then
    container_runtime=podman
else
    container_runtime=docker
fi
if ! "$container_runtime" image inspect "$pinned_image" >/dev/null 2>&1; then
    printf 'Pinned renderer image is not present locally. Pull only that image first:\n  %s pull %s\n' "${compose_command[*]}" "$pinned_image" >&2
    exit 1
fi

OCR_CONFORMANCE_APP_KEY="base64:$(openssl rand -base64 32)"
OCR_CONFORMANCE_DB_PASSWORD=$(openssl rand -hex 32)
export OCR_CONFORMANCE_APP_KEY OCR_CONFORMANCE_DB_PASSWORD

export OCR_CONFORMANCE_SCRATCH
OCR_CONFORMANCE_SCRATCH=$(mktemp -d "${TMPDIR:-/tmp}/envai-docx-pdf.XXXXXXXX")
project="envai-docx-pdf-${OCR_CONFORMANCE_SCRATCH##*.}"
project=${project,,}
stack="${compose_command[*]} --env-file /dev/null -p $project -f scripts/verification/protected-ocr.compose.yaml"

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

mkdir -p "$OCR_CONFORMANCE_SCRATCH"/{coverage,storage/framework/views}

fixture_source="${DOCX_PDF_FIXTURE:-$HOME/artifacts/din-din-local/fixtures/ocr-document.docx}"
if [[ -s "$fixture_source" ]]; then
    cp -- "$fixture_source" "$OCR_CONFORMANCE_SCRATCH/ocr-document.docx"
else
    python3 - "$OCR_CONFORMANCE_SCRATCH/ocr-document.docx" <<'PY'
import sys
import zipfile

files = {
    "[Content_Types].xml": '<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>',
    "_rels/.rels": '<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package-relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>',
    "word/document.xml": '<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t xml:space="preserve">Synthetic OCR fixture for BudgetMind.</w:t></w:r></w:p><w:p><w:r><w:t xml:space="preserve">Contact marta@example.com for details.</w:t></w:r></w:p></w:body></w:document>',
}
with zipfile.ZipFile(sys.argv[1], "w") as archive:
    for name, content in files.items():
        info = zipfile.ZipInfo(name, date_time=(1980, 1, 1, 0, 0, 0))
        info.compress_type = zipfile.ZIP_DEFLATED
        archive.writestr(info, content)
PY
fi

$stack up -d --wait --wait-timeout 90 --pull never --no-build pgsql redis docx-renderer

renderer_version=$($stack exec -T docx-renderer curl -fsS http://127.0.0.1:3000/version)
if [[ "$renderer_version" != "9.13.0" ]]; then
    printf 'Unexpected renderer version: %s\n' "$renderer_version" >&2
    exit 1
fi
printf 'renderer_version=%s\n' "$renderer_version"

run="$stack run -T --rm --no-deps --pull never"
make migrate DC="$run" ARGS='--force --quiet'
make test-laravel DC="$run -e ENVAI_DOCX_PDF_FIXTURE=/conformance/ocr-document.docx" ARGS='tests/Unit/ChatAttachments/DocxPdfRendererTest.php'
