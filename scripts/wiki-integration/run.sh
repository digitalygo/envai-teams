#!/usr/bin/env bash
set -euo pipefail
set -o pipefail

umask 077

db_password=""
db_admin_user=""
cp_port=""
pgsql_svc=""
cp_svc=""
evidence=""
wiki_service_token=""
wiki_ffs_token=""
envai_dsn=""
ffs_dsn=""
work=""
box=""
envai_db=""
ffs_db=""
created_envai=0
created_ffs=0
cleanup_failed=0

die() {
    printf '%s\n' "$*" >&2
    exit 1
}

require_private_file() {
    local path=$1 label=$2 mode
    [[ -f "$path" && ! -L "$path" ]] || die "$label must be a regular non-symlink file."
    [[ -s "$path" ]] || die "$label must not be empty."
    mode=$(stat -c '%a' -- "$path")
    (( (8#$mode & 8#077) == 0 )) || die "$label must not be group or world accessible."
}

ipv4_private() {
    local a b c d
    IFS=. read -r a b c d <<< "$1"
    [[ $a =~ ^[0-9]+$ && $b =~ ^[0-9]+$ && $c =~ ^[0-9]+$ && $d =~ ^[0-9]+$ ]] || return 1
    (( a <= 255 && b <= 255 && c <= 255 && d <= 255 )) || return 1
    (( a == 10 || (a == 172 && b >= 16 && b <= 31) || (a == 192 && b == 168) ))
}

validate_database_name() {
    [[ $1 =~ ^wiki_smoke_(envai|ffs)_[a-z0-9_]+$ ]]
}

sanitize_stream() {
    local text
    text=$(cat)
    if [[ -n $db_password ]]; then text=${text//$db_password/[redacted]}; fi
    if [[ -n $wiki_service_token ]]; then text=${text//$wiki_service_token/[redacted]}; fi
    if [[ -n $wiki_ffs_token ]]; then text=${text//$wiki_ffs_token/[redacted]}; fi
    if [[ -n $envai_dsn ]]; then text=${text//$envai_dsn/[redacted]}; fi
    if [[ -n $ffs_dsn ]]; then text=${text//$ffs_dsn/[redacted]}; fi
    printf '%s\n' "$text"
}

dump_container_file() {
    local source=$1 destination=$2
    _c exec -T "$cp_svc" cat "$source" 2>/dev/null | sanitize_stream > "$destination" || true
}

stop_process() {
    local pidfile=$1 marker=$2 pid command
    pid=$(_c exec -T "$cp_svc" cat "$pidfile" 2>/dev/null | tr -d '\r\n') || return 0
    [[ $pid =~ ^[0-9]+$ ]] || return 0
    command=$(_c exec -T "$cp_svc" sh -c 'tr "\0" " " < "/proc/$1/cmdline"' _ "$pid" 2>/dev/null) || return 0
    [[ $command == *"$marker"* ]] || return 0
    _c exec -T "$cp_svc" kill -TERM "$pid" >/dev/null 2>&1 || true
    for _ in $(seq 1 20); do
        _c exec -T "$cp_svc" kill -0 "$pid" >/dev/null 2>&1 || return 0
        sleep 0.1
    done
    _c exec -T "$cp_svc" kill -KILL "$pid" >/dev/null 2>&1 || true
}

drop_database() {
    local database=$1 output status remaining
    output=$(_c exec -T -e PGPASSWORD "$pgsql_svc" psql -h 127.0.0.1 -U "$db_admin_user" -d postgres -v ON_ERROR_STOP=1 -c "DROP DATABASE IF EXISTS \"$database\"" 2>&1)
    status=$?
    printf '%s\n' "$output" >> "$evidence/cleanup.log"
    if (( status != 0 )); then
        printf 'database drop failed for %s; it may still exist\n' "$database" | tee -a "$evidence/cleanup.log"
        cleanup_failed=1
        return
    fi
    remaining=$(_c exec -T -e PGPASSWORD "$pgsql_svc" psql -h 127.0.0.1 -U "$db_admin_user" -d postgres -v ON_ERROR_STOP=1 -Atc "SELECT count(*) FROM pg_database WHERE datname = '$database'" 2>/dev/null) || remaining=unknown
    if [[ $remaining == 0 ]]; then
        printf 'database %s verified absent\n' "$database" | tee -a "$evidence/cleanup.log"
    else
        printf 'database %s could not be verified absent (count=%s)\n' "$database" "$remaining" | tee -a "$evidence/cleanup.log"
        cleanup_failed=1
    fi
}

cleanup() {
    local status=$?
    set +e
    trap - EXIT
    if [[ -n $box ]]; then
        dump_container_file "$box/ffs.log" "$evidence/ffs.log"
        dump_container_file "$box/laravel.log" "$evidence/laravel.log"
        stop_process "$box/ffs.pid" "$box/ffs-api"
        stop_process "$box/laravel.pid" "php -S 127.0.0.1:$cp_port"
        if ! _c exec -T "$cp_svc" rm -rf -- "$box" >/dev/null 2>&1; then
            printf 'run artifacts could not be removed: %s\n' "$box" >&2
            cleanup_failed=1
        elif ! _c exec -T "$cp_svc" test ! -e "$box" >/dev/null 2>&1; then
            printf 'run artifacts still exist after removal: %s\n' "$box" >&2
            cleanup_failed=1
        fi
    fi
    if (( created_ffs )); then drop_database "$ffs_db"; fi
    if (( created_envai )); then drop_database "$envai_db"; fi
    if [[ -n $work && -d $work ]]; then
        if ! rm -rf -- "$work"; then
            printf 'local run directory could not be removed: %s\n' "$work" >&2
            cleanup_failed=1
        fi
    fi
    if (( cleanup_failed )) && (( status == 0 )); then
        status=1
    fi
    exit "$status"
}

pick_port() {
    local port attempt
    for attempt in $(seq 1 50); do
        port=$(shuf -i 20000-29999 -n 1)
        if ! _c exec -T "$cp_svc" bash -c "exec 3<>/dev/tcp/127.0.0.1/$port" 2>/dev/null; then
            printf '%s\n' "$port"
            return 0
        fi
    done
    return 1
}

main() {
    [[ -n "${H:-}" ]] || die "Set H to the private harness directory that owns php-tests.lock."
    [[ -d $H ]] || die "H must be an existing private harness directory."
    H=$(cd "$H" && pwd)
    [[ -f $H/php-tests.lock ]] || die "H must contain php-tests.lock."
    [[ "${WIKI_SMOKE_DISPOSABLE_DATABASES:-}" == 1 ]] || die "Explicit WIKI_SMOKE_DISPOSABLE_DATABASES=1 is required."
    [[ -n "${FFS_REPO:-}" ]] || die "Point FFS_REPO to the reviewed read-only FFS checkout."
    [[ -d $FFS_REPO ]] || die "FFS_REPO must be a directory."
    FFS_REPO=$(cd "$FFS_REPO" && pwd)
    fixtures_php=$(cd "$(dirname "$0")" && pwd)/fixtures.php
    [[ -f $FFS_REPO/go.mod && -d $FFS_REPO/cmd/api && -d $FFS_REPO/cmd/migrate ]] \
        || die "FFS_REPO must contain go.mod, cmd/api and cmd/migrate."
    [[ -n "${WIKI_SMOKE_DB_ADMIN_USER:-}" ]] || die "Set WIKI_SMOKE_DB_ADMIN_USER to the database administrator role."
    [[ $WIKI_SMOKE_DB_ADMIN_USER =~ ^[a-z_][a-z0-9_]{0,62}$ ]] || die "WIKI_SMOKE_DB_ADMIN_USER is not a valid role name."
    [[ $WIKI_SMOKE_DB_ADMIN_USER != root ]] || die "Root database users are not permitted."
    local password_file=${WIKI_SMOKE_DB_ADMIN_PASSWORD_FILE:-$H/secrets/postgres_password}
    require_private_file "$password_file" WIKI_SMOKE_DB_ADMIN_PASSWORD_FILE
    db_admin_user=$WIKI_SMOKE_DB_ADMIN_USER
    db_password=$(<"$password_file")
    [[ $db_password =~ ^[A-Za-z0-9._~-]{16,128}$ ]] || die "The database administrator password must be URL-safe and at least 16 characters."

    local compose=${WIKI_SMOKE_COMPOSE:-${COMPOSE:-}}
    if [[ -z $compose ]]; then
        if command -v podman >/dev/null 2>&1; then compose="podman compose"; else compose="docker compose"; fi
    fi
    read -r -a compose_argv <<< "$compose"
    _c() { "${compose_argv[@]}" "$@"; }

    pgsql_svc=${WIKI_SMOKE_PGSQL_SERVICE:-pgsql}
    [[ $pgsql_svc =~ ^[a-z][a-z0-9-]*$ && $pgsql_svc != localhost ]] \
        || die "WIKI_SMOKE_PGSQL_SERVICE must be an internal compose service name."
    cp_svc=control-plane
    toolchain_svc=${GWDEV:-gateway-dev}
    [[ -n $toolchain_svc ]] || die "GWDEV must name the Go toolchain service."

    _c exec -T "$pgsql_svc" pg_isready -d postgres >/dev/null 2>&1 \
        || die "The pgsql service is not running; this harness never starts the stack."
    _c exec -T "$cp_svc" test -d /var/www/html/vendor >/dev/null 2>&1 \
        || die "control-plane Composer dependencies are missing."
    local pgsql_ip
    pgsql_ip=$(_c exec -T "$cp_svc" getent hosts "$pgsql_svc" | awk 'NR == 1 { print $1 }') \
        || die "The pgsql compose service is not resolvable from control-plane."
    ipv4_private "$pgsql_ip" || die "The pgsql compose service must resolve to a private address."

    local evidence_root=${WIKI_SMOKE_EVIDENCE_DIR:-$H/logs}
    if [[ ! -d $evidence_root ]]; then
        mkdir -p -- "$evidence_root"
        chmod 700 -- "$evidence_root"
    fi
    local run_id
    run_id=$(date -u +%Y%m%d%H%M%S)_$(openssl rand -hex 4)
    evidence=$evidence_root/harness-corrected-wiki-$run_id
    mkdir -p -- "$evidence"
    chmod 700 -- "$evidence"
    envai_db=wiki_smoke_envai_$run_id
    ffs_db=wiki_smoke_ffs_$run_id
    validate_database_name "$envai_db" || die "Generated Envai database name is not valid."
    validate_database_name "$ffs_db" || die "Generated FFS database name is not valid."

    trap cleanup EXIT
    exec 9>"$H/php-tests.lock"
    flock 9

    export PGPASSWORD="$db_password"
    local admin_check
    admin_check=$(_c exec -T -e PGPASSWORD "$pgsql_svc" psql -h 127.0.0.1 -U "$WIKI_SMOKE_DB_ADMIN_USER" -d postgres -v ON_ERROR_STOP=1 -Atc 'SELECT current_user' 2>/dev/null) \
        || die "The database administrator connection failed."
    [[ $admin_check == "$WIKI_SMOKE_DB_ADMIN_USER" ]] || die "The database administrator connection resolved an unexpected role."

    local existing
    existing=$(_c exec -T -e PGPASSWORD "$pgsql_svc" psql -h 127.0.0.1 -U "$WIKI_SMOKE_DB_ADMIN_USER" -d postgres -v ON_ERROR_STOP=1 -Atc "SELECT count(*) FROM pg_database WHERE datname IN ('$envai_db', '$ffs_db')" 2>/dev/null) \
        || die "Unable to inspect disposable database names."
    [[ $existing == 0 ]] || die "Refusing to reuse an existing disposable database name."

    _c exec -T -e PGPASSWORD "$pgsql_svc" psql -h 127.0.0.1 -U "$WIKI_SMOKE_DB_ADMIN_USER" -d postgres -v ON_ERROR_STOP=1 -c "CREATE DATABASE \"$envai_db\"" > "$evidence/envai-createdb.log" 2>&1 \
        || die "Unable to create the disposable Envai database."
    created_envai=1
    _c exec -T -e PGPASSWORD "$pgsql_svc" psql -h 127.0.0.1 -U "$WIKI_SMOKE_DB_ADMIN_USER" -d postgres -v ON_ERROR_STOP=1 -c "CREATE DATABASE \"$ffs_db\"" > "$evidence/ffs-createdb.log" 2>&1 \
        || die "Unable to create the disposable FFS database."
    created_ffs=1

    work=$(mktemp -d "${TMPDIR:-/tmp}/wiki-smoke.XXXXXX")
    local outdir=$work/out
    mkdir -p -- "$outdir"
    chmod 700 -- "$work" "$outdir"

    _c run --rm --no-deps -v "$FFS_REPO":/ffs:ro -v "$outdir":/out "$toolchain_svc" \
        sh -c 'cd /ffs && GOPROXY=off GOFLAGS=-mod=readonly CGO_ENABLED=0 go build -o /out/ffs-api ./cmd/api && GOPROXY=off GOFLAGS=-mod=readonly CGO_ENABLED=0 go build -o /out/ffs-migrate ./cmd/migrate' \
        > "$evidence/ffs-build.log" 2>&1 \
        || die "The external FFS checkout did not build in the Go toolchain container."
    [[ -x $outdir/ffs-api && -x $outdir/ffs-migrate ]] || die "The FFS build did not produce executable binaries."

    box=/tmp/wiki-smoke-$run_id
    _c exec -T "$cp_svc" test ! -e "$box" >/dev/null 2>&1 || die "The run directory already exists."
    _c exec -T "$cp_svc" mkdir -p -- "$box" || die "Unable to create the container run directory."
    _c exec -T "$cp_svc" chmod 700 -- "$box"
    _c cp "$outdir/ffs-api" "$cp_svc:$box/ffs-api"
    _c cp "$outdir/ffs-migrate" "$cp_svc:$box/ffs-migrate"
    _c cp "$fixtures_php" "$cp_svc:$box/fixtures.php"
    _c exec -T "$cp_svc" chmod 700 "$box/ffs-api" "$box/ffs-migrate" "$box/fixtures.php"

    ffs_dsn="postgres://${WIKI_SMOKE_DB_ADMIN_USER}:${db_password}@${pgsql_svc}:5432/${ffs_db}?sslmode=disable"
    export POSTGRES_DSN="$ffs_dsn"
    _c exec -T -e POSTGRES_DSN "$cp_svc" "$box/ffs-migrate" 2>&1 | sanitize_stream > "$evidence/ffs-migrate.log" \
        || die "FFS migrations failed on the disposable database."

    export APP_ENV=testing WIKI_SMOKE_DISPOSABLE_DATABASES=1
    export WIKI_SMOKE_STATE="$box/state.json" WIKI_SMOKE_APP_PATH=/var/www/html
    export DB_HOST="$pgsql_svc" DB_PORT=5432 DB_DATABASE="$envai_db"
    export DB_USERNAME="$WIKI_SMOKE_DB_ADMIN_USER" DB_PASSWORD="$db_password"
    export WIKI_ENABLED=true WIKI_SOURCE_DISK=local QUEUE_CONNECTION=database CACHE_STORE=array

    [[ -z $(_c exec -T "$cp_svc" printenv DB_URL 2>/dev/null || true) ]] \
        || die "The control-plane DB_URL override is not permitted by this harness."
    _c exec -T "$cp_svc" test ! -e /var/www/html/bootstrap/cache/config.php \
        || die "Remove the cached Laravel configuration before running the smoke."
    local actual_database
    actual_database=$(_c exec -T -e DB_DATABASE "$cp_svc" php -r 'require "vendor/autoload.php"; $app = require "bootstrap/app.php"; $app->make(Illuminate\Contracts\Console\Kernel::class)->bootstrap(); echo config("database.connections.pgsql.database");')
    [[ $actual_database == "$envai_db" ]] || die "Laravel did not resolve the disposable database target."

    _c exec -T -e APP_ENV -e DB_HOST -e DB_PORT -e DB_DATABASE -e DB_USERNAME -e DB_PASSWORD \
        -e QUEUE_CONNECTION -e CACHE_STORE -e WIKI_ENABLED -e WIKI_SOURCE_DISK \
        "$cp_svc" php artisan migrate --force --no-interaction 2>&1 | sanitize_stream > "$evidence/envai-migrations.log" \
        || die "Laravel migrations failed on the disposable Envai database."
    local table_count
    table_count=$(_c exec -T -e PGPASSWORD "$pgsql_svc" psql -h 127.0.0.1 -U "$WIKI_SMOKE_DB_ADMIN_USER" -d "$envai_db" -v ON_ERROR_STOP=1 -Atc "SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public'" 2>/dev/null) \
        || die "Unable to verify the Laravel disposable database schema."
    (( table_count > 0 )) || die "Laravel migrations produced no tables."
    local ffs_table_count
    ffs_table_count=$(_c exec -T -e PGPASSWORD "$pgsql_svc" psql -h 127.0.0.1 -U "$WIKI_SMOKE_DB_ADMIN_USER" -d "$ffs_db" -v ON_ERROR_STOP=1 -Atc "SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public'" 2>/dev/null) \
        || die "Unable to verify the FFS disposable database schema."
    (( ffs_table_count > 0 )) || die "FFS migrations produced no tables."

    wiki_service_token=$(openssl rand -hex 32)
    wiki_ffs_token=$(openssl rand -hex 32)
    local wiki_ffs_token_sha256
    wiki_ffs_token_sha256=$(printf '%s' "$wiki_ffs_token" | sha256sum | cut -d' ' -f1)
    FFS_MANAGED_CREDENTIALS="[{\"token_sha256\":\"$wiki_ffs_token_sha256\",\"namespace\":\"envai\",\"workspaces\":[\"*\"],\"capabilities\":[\"read\",\"artifact_write\",\"outbox\",\"lifecycle\"]}]"
    export WIKI_SERVICE_TOKEN="$wiki_service_token"
    export WIKI_FFS_SERVICE_TOKEN="$wiki_ffs_token"
    export FFS_MANAGED_CREDENTIALS
    export S3_ENDPOINT=http://127.0.0.1:9 S3_ACCESS_KEY_ID=synthetic S3_SECRET_ACCESS_KEY=synthetic
    export S3_BUCKET=unused S3_KEY_PREFIX=wiki-smoke S3_REGION=us-east-1

    local ffs_port
    ffs_port=$(pick_port) || die "Unable to find a free loopback port for FFS."
    for _ in $(seq 1 20); do
        cp_port=$(pick_port) || die "Unable to find a free loopback port for Laravel."
        [[ $cp_port != "$ffs_port" ]] && break
    done
    [[ $cp_port != "$ffs_port" ]] || die "Unable to allocate distinct loopback ports."
    export HTTP_PORT="$ffs_port"
    export WIKI_FFS_API_URL="http://127.0.0.1:$ffs_port"
    export WIKI_SMOKE_CP_URL="http://127.0.0.1:$cp_port"
    export WIKI_SMOKE_FFS_URL="$WIKI_FFS_API_URL"

    local fixture_env=(
        -e APP_ENV -e WIKI_SMOKE_DISPOSABLE_DATABASES -e WIKI_SMOKE_STATE -e WIKI_SMOKE_APP_PATH
        -e DB_HOST -e DB_PORT -e DB_DATABASE -e DB_USERNAME -e DB_PASSWORD
        -e WIKI_ENABLED -e WIKI_SOURCE_DISK -e QUEUE_CONNECTION -e CACHE_STORE
        -e WIKI_SERVICE_TOKEN -e WIKI_FFS_SERVICE_TOKEN -e WIKI_FFS_API_URL
    )

    _c exec -d -e HTTP_PORT -e POSTGRES_DSN -e FFS_MANAGED_CREDENTIALS \
        -e S3_ENDPOINT -e S3_ACCESS_KEY_ID -e S3_SECRET_ACCESS_KEY -e S3_BUCKET -e S3_KEY_PREFIX -e S3_REGION \
        "$cp_svc" sh -c 'echo $$ > "$1"; exec "$0" >> "$2" 2>&1' \
        "$box/ffs-api" "$box/ffs.pid" "$box/ffs.log"
    _c exec -d "${fixture_env[@]}" "$cp_svc" \
        sh -c 'echo $$ > "$2"; cd /var/www/html && exec php -S 127.0.0.1:"$1" -t public public/index.php >> "$3" 2>&1' \
        _ "$cp_port" "$box/laravel.pid" "$box/laravel.log"

    local ready=0
    for _ in $(seq 1 200); do
        if _c exec -T "$cp_svc" sh -c 'curl --silent --fail "$1/healthz" >/dev/null && curl --silent --fail "$2/up" >/dev/null' _ "$WIKI_FFS_API_URL" "$WIKI_SMOKE_CP_URL" 2>/dev/null; then
            ready=1
            break
        fi
        sleep 0.25
    done
    if (( ready == 0 )); then
        dump_container_file "$box/ffs.log" "$evidence/ffs.log"
        dump_container_file "$box/laravel.log" "$evidence/laravel.log"
        die "The smoke servers did not become healthy."
    fi

    _c exec -T "${fixture_env[@]}" "$cp_svc" php "$box/fixtures.php" seed 2>&1 | sanitize_stream > "$evidence/fixture-seed.log" \
        || die "The Laravel smoke fixture failed."

    _c run --rm --no-deps -v "$outdir":/out "$toolchain_svc" \
        sh -c 'cd /src && CGO_ENABLED=0 go test -c -o /out/wiki-smoke.test ./internal/wiki' \
        > "$evidence/test-build.log" 2>&1 \
        || die "The Go smoke test binary did not build."
    _c cp "$outdir/wiki-smoke.test" "$cp_svc:$box/wiki-smoke.test"
    _c exec -T "$cp_svc" chmod 700 "$box/wiki-smoke.test"

    envai_dsn="postgres://${WIKI_SMOKE_DB_ADMIN_USER}:${db_password}@${pgsql_svc}:5432/${envai_db}?sslmode=disable"
    export TEST_DATABASE_URL="$envai_dsn"
    export WIKI_SMOKE_FIXTURES="$box/fixtures.php"
    local test_status=0
    _c exec -T "${fixture_env[@]}" \
        -e WIKI_SMOKE_FIXTURES -e WIKI_SMOKE_CP_URL -e WIKI_SMOKE_FFS_URL -e TEST_DATABASE_URL \
        "$cp_svc" "$box/wiki-smoke.test" -test.run '^TestCrossRuntimeWikiLifecycle$' -test.v -test.timeout 300s \
        2>&1 | sanitize_stream | tee "$evidence/wiki-smoke.log" || test_status=${PIPESTATUS[0]}

    printf 'evidence: %s\n' "$evidence"
    exit "$test_status"
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
    main "$@"
fi
