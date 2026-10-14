set -euo pipefail
: "${FFS_REPO:?Point FFS_REPO to the reviewed FFS checkout}"
: "${FFS_DATABASE_URL:?Provide a separate disposable FFS PostgreSQL database}"
: "${DATABASE_URL:?Provide a disposable Envai PostgreSQL database}"
if [ "${WIKI_SMOKE_DISPOSABLE_DATABASES:-}" != 1 ]; then
    printf '%s\n' 'Explicit WIKI_SMOKE_DISPOSABLE_DATABASES=1 is required.' >&2
    exit 1
fi
root=$(cd "$(dirname "$0")/../.." && pwd)
work=$(mktemp -d)
export WIKI_SMOKE_STATE="$work/state.json"
export WIKI_SMOKE_FIXTURES="$root/scripts/wiki-integration/fixtures.php"
export WIKI_SMOKE_CP_URL=http://127.0.0.1:26081
export WIKI_SMOKE_FFS_URL=http://127.0.0.1:26080
export WIKI_SERVICE_TOKEN=synthetic-wiki-service-token
export WIKI_FFS_SERVICE_TOKEN=synthetic-wiki-ffs-token
export WIKI_FFS_API_URL="$WIKI_SMOKE_FFS_URL"
export WIKI_ENABLED=true APP_ENV=testing
export APP_KEY=base64:u7tgI3tC3vPM0KpILeqVAG9ArTffeaGQUKJJIo/Z0m8=
export WIKI_SOURCE_DISK=local QUEUE_CONNECTION=database CACHE_STORE=array
export TEST_DATABASE_URL="$DATABASE_URL"
cleanup() {
    php "$WIKI_SMOKE_FIXTURES" cleanup >/dev/null 2>&1 || true
    [ -z "${cp_pid:-}" ] || kill "$cp_pid" 2>/dev/null || true
    [ -z "${ffs_pid:-}" ] || kill "$ffs_pid" 2>/dev/null || true
    printf 'Cross-runtime logs: %s\n' "$work"
}
trap cleanup EXIT
(cd "$FFS_REPO" && go build -o "$work/ffs-api" ./cmd/api && go build -o "$work/ffs-migrate" ./cmd/migrate)
POSTGRES_DSN="$FFS_DATABASE_URL" "$work/ffs-migrate" >"$work/ffs-migrations.log" 2>&1
(cd "$root/apps/control-plane" && php artisan migrate --force) >"$work/envai-migrations.log" 2>&1
credentials=$(php -r 'echo json_encode([["token_sha256"=>hash("sha256",getenv("WIKI_FFS_SERVICE_TOKEN")),"namespace"=>"envai","workspaces"=>["*"],"capabilities"=>["read","artifact_write","outbox","lifecycle"]]]);')
HTTP_PORT=26080 POSTGRES_DSN="$FFS_DATABASE_URL" FFS_MANAGED_CREDENTIALS="$credentials" S3_ENDPOINT=http://127.0.0.1:9 S3_ACCESS_KEY_ID=synthetic S3_SECRET_ACCESS_KEY=synthetic S3_BUCKET=unused S3_KEY_PREFIX=wiki-smoke S3_REGION=us-east-1 "$work/ffs-api" >"$work/ffs.log" 2>&1 &
ffs_pid=$!
(cd "$root/apps/control-plane" && php -S 127.0.0.1:26081 -t public public/index.php) >"$work/control-plane.log" 2>&1 &
cp_pid=$!
for attempt in $(seq 1 100); do
    if curl --silent --fail "$WIKI_SMOKE_CP_URL/up" >/dev/null && curl --silent --fail "$WIKI_SMOKE_FFS_URL/healthz" >/dev/null; then break; fi
    if [ "$attempt" = 100 ]; then cat "$work/ffs.log" "$work/control-plane.log"; exit 1; fi
    sleep 0.1
done
php "$WIKI_SMOKE_FIXTURES" seed
(cd "$root/apps/execution-plane" && go test -race -count=1 -run '^TestCrossRuntimeWikiLifecycle$' ./internal/wiki -v)
