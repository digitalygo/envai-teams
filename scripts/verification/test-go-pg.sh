#!/usr/bin/env bash
set -euo pipefail
set -o pipefail

umask 077
CP_SERVICE=${CP_SERVICE:-control-plane}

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

validate_database_url() {
    local url=$1 label=$2 allowed_database=${3:-testing} rest authority userinfo user hostport host path database
    [[ $url == postgres://* || $url == postgresql://* ]] || return 1
    rest=${url#*://}
    [[ $rest == */* ]] || return 1
    authority=${rest%%/*}
    path=${rest#*/}
    [[ -n $authority && -n $path ]] || return 1
    userinfo=${authority%@*}
    hostport=${authority##*@}
    user=${userinfo%%:*}
    host=${hostport%%:*}
    database=${path%%\?*}
    [[ -n $host && -n $database ]] || return 1
    [[ $user != root ]] || return 1
    [[ $database == "$allowed_database" ]] || return 1
    case $host in
        localhost|127.*|0.0.0.0|::1|host.docker.internal) return 1 ;;
    esac
    if [[ $host =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
        ipv4_private "$host" || return 1
    elif [[ $host =~ ^[a-z][a-z0-9-]*$ ]]; then
        [[ $host != localhost ]] || return 1
    else
        return 1
    fi
    printf '%s\n' "$host"
}

main() {
    [[ -n "${H:-}" ]] || die "Set H to the private harness directory that owns php-tests.lock."
    [[ -d $H ]] || die "H must be an existing private harness directory."
    H=$(cd "$H" && pwd)
    [[ -f $H/php-tests.lock ]] || die "H must contain php-tests.lock."
    [[ -n "${TEST_DATABASE_URL:-}" ]] || die "Export TEST_DATABASE_URL for the already migrated testing database."
    [[ -n "${COMPOSE:-}" ]] || die "COMPOSE must name the compose command."
    [[ -n "${GWDEV:-}" ]] || die "GWDEV must name the Go toolchain service."

    local test_host
    test_host=$(validate_database_url "$TEST_DATABASE_URL" TEST_DATABASE_URL) \
        || die "TEST_DATABASE_URL must target the dedicated testing database on the internal compose network, not localhost or a public host."
    [[ $test_host == pgsql || $test_host == postgres ]] || ipv4_private "$test_host" \
        || die "TEST_DATABASE_URL must use the pgsql compose service or a private address."

    local db_url_host
    if [[ -n "${DB_URL:-}" ]]; then
        db_url_host=$(validate_database_url "$DB_URL" DB_URL) \
            || die "DB_URL must target the dedicated testing database and must not override it."
    fi
    if [[ -n "${DATABASE_URL:-}" ]]; then
        db_url_host=$(validate_database_url "$DATABASE_URL" DATABASE_URL) \
            || die "DATABASE_URL must target the dedicated testing database and must not override it."
    fi
    if [[ -n "${TEST_DATABASE_RUNTIME_URL:-}" ]]; then
        db_url_host=$(validate_database_url "$TEST_DATABASE_RUNTIME_URL" TEST_DATABASE_RUNTIME_URL) \
            || die "TEST_DATABASE_RUNTIME_URL must target the dedicated testing database on the internal compose network."
        [[ $db_url_host == pgbouncer ]] || ipv4_private "$db_url_host" \
            || die "TEST_DATABASE_RUNTIME_URL must use the pgbouncer compose service or a private address."
    fi
    if [[ -n "${TEST_DATABASE_RUNTIME_ADMIN_URL:-}" ]]; then
        db_url_host=$(validate_database_url "$TEST_DATABASE_RUNTIME_ADMIN_URL" TEST_DATABASE_RUNTIME_ADMIN_URL pgbouncer) \
            || die "TEST_DATABASE_RUNTIME_ADMIN_URL must target the pgbouncer administration database."
        [[ $db_url_host == pgbouncer ]] || ipv4_private "$db_url_host" \
            || die "TEST_DATABASE_RUNTIME_ADMIN_URL must use the pgbouncer compose service or a private address."
    fi

    read -r -a compose_argv <<< "${COMPOSE}"
    _c() { "${compose_argv[@]}" "$@"; }

    export DB_DATABASE=testing

    local evidence=${GO_PG_EVIDENCE_DIR:-$H/logs}
    if [[ ! -d $evidence ]]; then
        mkdir -p -- "$evidence"
        chmod 700 -- "$evidence"
    fi
    local evidence_log=$evidence/harness-corrected-go-pg-$(date +%Y%m%dT%H%M%S)_$$.log

    printf 'database target: %s (testing)\n' "$test_host" | tee "$evidence_log"
    printf 'lock: %s\n' "$H/php-tests.lock" | tee -a "$evidence_log"

    _c exec -T "$CP_SERVICE" test ! -e /var/www/html/bootstrap/cache/config.php \
        || die "Remove the cached Laravel configuration before running the database suite."
    local db_url
    db_url=$(_c exec -T "$CP_SERVICE" printenv DB_URL 2>/dev/null || true)
    if [[ -n $db_url ]]; then
        validate_database_url "$db_url" DB_URL >/dev/null \
            || die "The control-plane DB_URL overrides the testing database."
    fi
    local actual_database
    actual_database=$(_c exec -T -e DB_DATABASE "$CP_SERVICE" php -r 'require "vendor/autoload.php"; $app = require "bootstrap/app.php"; $app->make(Illuminate\Contracts\Console\Kernel::class)->bootstrap(); echo config("database.connections.pgsql.database");')
    [[ $actual_database == testing ]] || die "The control-plane database target is not testing."

    local race_support
    race_support=$(_c run --rm --no-deps "$GWDEV" sh -c 'test "$(go env CGO_ENABLED)" = 1 && command -v gcc >/dev/null 2>&1 && command -v cc >/dev/null 2>&1 && printf race-supported') || true
    [[ $race_support == race-supported ]] \
        || die "The Go toolchain service does not support the required -race build. Refusing to run without it."

    exec 9>"$H/php-tests.lock"
    flock 9

    local migration_status
    migration_status=$(_c exec -T -e DB_DATABASE "$CP_SERVICE" php artisan migrate:status --no-interaction 2>&1) \
        || die "The Laravel testing database is not migrated or not reachable."
    if grep -q 'Pending' <<< "$migration_status"; then
        die "The Laravel testing database has pending migrations."
    fi
    printf 'Laravel testing database migrations are applied\n' | tee -a "$evidence_log"

    local runtime_password_file=${TEST_DATABASE_RUNTIME_PASSWORD_FILE:-$H/secrets/runtime_postgres_password}
    if [[ -n "${TEST_DATABASE_RUNTIME_URL:-}" && -f $runtime_password_file ]]; then
        require_private_file "$runtime_password_file" TEST_DATABASE_RUNTIME_PASSWORD_FILE
        RUNTIME_DB_PASSWORD=$(<"$runtime_password_file")
        export RUNTIME_DB_PASSWORD
        _c exec -T "$CP_SERVICE" test -f /var/scripts/scenario-testing/provision-role.php \
            || die "Runtime role provisioning requires the private H compose harness mount."
        _c exec -T -e RUNTIME_DB_PASSWORD -e DB_DATABASE "$CP_SERVICE" \
            php < "$H/verification/provision_runtime_role.php" 2>&1 | tee -a "$evidence_log"
    fi

    local coverage_dir=${GO_PG_COVERAGE_DIR:-$H/coverage}
    if [[ ! -d $coverage_dir ]]; then
        mkdir -p -- "$coverage_dir"
        chmod 700 -- "$coverage_dir"
    fi

    export ENVAI_PGBOUNCER_TEST=1
    local -a packages
    if [[ -n "${GO_PG_PACKAGES:-}" ]]; then
        read -r -a packages <<< "$GO_PG_PACKAGES"
    else
        packages=(./internal/vfsguard/ ./internal/wiki/ ./internal/usage/ ./internal/completions/ ./internal/chat/ ./internal/orchestrator/ ./internal/chatcontext/ ./internal/auth/)
    fi
    local test_status=0
    _c run --rm \
        -e TEST_DATABASE_URL \
        -e TEST_DATABASE_RUNTIME_URL \
        -e TEST_DATABASE_RUNTIME_ADMIN_URL \
        -e DATABASE_URL \
        -e ENVAI_PGBOUNCER_TEST \
        -v "$coverage_dir":/coverage \
        "$GWDEV" go test -race -count=1 -p 1 -v -timeout 900s \
        -coverprofile=/coverage/go-integration.out -coverpkg=./... \
        "${packages[@]}" \
        2>&1 | tee -a "$evidence_log" || test_status=${PIPESTATUS[0]}

    printf 'evidence: %s\n' "$evidence_log" | tee -a "$evidence_log"
    exit "$test_status"
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
    main "$@"
fi
