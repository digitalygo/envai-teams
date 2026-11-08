#!/usr/bin/env bash
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
temp=$(mktemp -d "${TMPDIR:-/tmp}/envai-harness-test.XXXXXX")
trap 'rm -rf -- "$temp"' EXIT

failures=0
fail() {
    printf 'FAIL: %s\n' "$*" >&2
    failures=$((failures + 1))
}
pass() {
    printf 'ok: %s\n' "$*"
}
assert_ok() {
    local description=$1
    shift
    if "$@"; then pass "$description"; else fail "$description"; fi
}
assert_fail() {
    local description=$1
    shift
    if "$@"; then fail "$description"; else pass "$description"; fi
}
assert_contains() {
    local description=$1 haystack=$2 needle=$3
    if [[ $haystack == *"$needle"* ]]; then pass "$description"; else fail "$description"; fi
}
assert_not_contains() {
    local description=$1 haystack=$2 needle=$3
    if [[ $haystack != *"$needle"* ]]; then pass "$description"; else fail "$description"; fi
}
argv_has_token_for() {
    local directory=$1 marker=$2 needle=$3 file token has_marker
    for file in "$directory"/argv/*.argv; do
        [[ -e $file ]] || continue
        local -a tokens=()
        mapfile -d '' -t tokens < "$file"
        has_marker=0
        for token in "${tokens[@]}"; do
            if [[ $token == "$marker" || $token == *"$marker" ]]; then has_marker=1; break; fi
        done
        (( has_marker )) || continue
        for token in "${tokens[@]}"; do
            [[ $token == "$needle" ]] && return 0
        done
    done
    return 1
}
argv_has_adjacent_for() {
    local directory=$1 marker=$2 left=$3 right=$4 file token has_marker index
    for file in "$directory"/argv/*.argv; do
        [[ -e $file ]] || continue
        local -a tokens=()
        mapfile -d '' -t tokens < "$file"
        has_marker=0
        for token in "${tokens[@]}"; do
            if [[ $token == "$marker" || $token == *"$marker" ]]; then has_marker=1; break; fi
        done
        (( has_marker )) || continue
        for ((index = 0; index + 1 < ${#tokens[@]}; index++)); do
            if [[ ${tokens[index]} == "$left" && ${tokens[index + 1]} == "$right" ]]; then return 0; fi
        done
    done
    return 1
}

makefile=$root/Makefile
go_script=$root/scripts/verification/test-go-pg.sh
wiki_script=$root/scripts/wiki-integration/run.sh

assert_not_contains 'Makefile no longer reads DB_USERNAME from root .env at parse time' \
    "$(grep -F 'DB_USERNAME ?=' "$makefile" || true)" 'DB_USERNAME ?='
assert_not_contains 'Makefile no longer reads DB_PASSWORD from root .env at parse time' \
    "$(grep -F 'DB_PASSWORD ?=' "$makefile" || true)" 'DB_PASSWORD ?='
assert_not_contains 'test-go-pg recipe does not reset migrations' \
    "$(awk '/^test-go-pg:/{flag=1;next}/^$/{flag=0}flag' "$makefile")" 'migrate:fresh'
assert_not_contains 'test-go-pg recipe does not start the stack' \
    "$(awk '/^test-go-pg:/{flag=1;next}/^$/{flag=0}flag' "$makefile")" ' up -d'
assert_not_contains 'Go harness does not put inline environment values on the command line' \
    "$(grep -E -- '-e [A-Z_][A-Z0-9_]*=' "$go_script" || true)" '-e '
assert_not_contains 'Wiki harness does not put inline environment values on the command line' \
    "$(grep -E -- '-e [A-Z_][A-Z0-9_]*=' "$wiki_script" || true)" '-e '
assert_not_contains 'Go harness never uses privileged container users' \
    "$(grep -F -- '--user 0' "$go_script" || true)" '--user 0'
assert_not_contains 'Wiki harness never uses privileged container users' \
    "$(grep -F -- '--user 0' "$wiki_script" || true)" '--user 0'
assert_not_contains 'Wiki harness never makes shared directories world writable' \
    "$(grep -E 'chmod (0777|777|-R 0777|-R 777)' "$wiki_script" || true)" 'chmod'
assert_not_contains 'Wiki harness never binds the application server publicly' \
    "$(grep -F '0.0.0.0' "$wiki_script" || true)" '0.0.0.0'
assert_not_contains 'Wiki harness never resets migrations' \
    "$(grep -F 'migrate:fresh' "$wiki_script" || true)" 'migrate:fresh'
assert_not_contains 'Wiki harness never starts or stops the shared stack' \
    "$(grep -E '(_c|compose) (up|down)' "$wiki_script" || true)" '_c'
assert_not_contains 'Wiki harness does not use a fixed shared run directory' \
    "$(grep -E 'box=/tmp/wiki-smoke"?$' "$wiki_script" || true)" 'box=/tmp/wiki-smoke'
assert_contains 'Wiki harness uses a unique run directory' \
    "$(grep -F 'box=/tmp/wiki-smoke-$run_id' "$wiki_script")" 'box=/tmp/wiki-smoke-'
assert_contains 'Wiki harness sanitizes the final Go test stream before tee' \
    "$(grep -F '2>&1 | sanitize_stream | tee "$evidence/wiki-smoke.log"' "$wiki_script")" 'sanitize_stream'

validate_url() {
    bash -c 'source "$1"; validate_database_url "$2" TEST_DATABASE_URL' _ "$go_script" "$1"
}

assert_eq() {
    local description=$1 expected=$2 actual=$3
    if [[ $actual == "$expected" ]]; then pass "$description"; else fail "$description (expected $expected, got $actual)"; fi
}

assert_eq 'Internal pgbouncer testing URL is accepted' pgbouncer \
    "$(validate_url 'postgres://user:pass@pgbouncer:6432/testing?sslmode=disable')"
assert_eq 'Private address testing URL is accepted' 10.89.77.2 \
    "$(validate_url 'postgres://user:pass@10.89.77.2:5432/testing?sslmode=disable')"
assert_fail 'Localhost URL is rejected' validate_url 'postgres://user:pass@localhost:5432/testing'
assert_fail 'Loopback URL is rejected' validate_url 'postgres://user:pass@127.0.0.1:5432/testing'
assert_fail 'Docker host bridge URL is rejected' validate_url 'postgres://user:pass@host.docker.internal:5432/testing'
assert_fail 'Public hostname URL is rejected' validate_url 'postgres://user:pass@db.example.com:5432/testing'
assert_fail 'Non-testing database is rejected' validate_url 'postgres://user:pass@pgbouncer:6432/production'
assert_fail 'Root database user is rejected' validate_url 'postgres://root:pass@pgbouncer:6432/testing'
assert_fail 'Non-PostgreSQL URL is rejected' validate_url 'mysql://user:pass@pgbouncer:3306/testing'
assert_eq 'Pgbouncer administration database is accepted for the admin URL' pgbouncer \
    "$(bash -c 'source "$1"; validate_database_url "$2" TEST_DATABASE_RUNTIME_ADMIN_URL pgbouncer' _ "$go_script" 'postgres://user:pass@pgbouncer:6432/pgbouncer?sslmode=disable')"
assert_fail 'A testing database is not accepted as the pgbouncer administration database' \
    bash -c 'source "$1"; validate_database_url "$2" TEST_DATABASE_RUNTIME_ADMIN_URL pgbouncer' _ "$go_script" 'postgres://user:pass@pgbouncer:6432/testing'

validate_name() {
    bash -c 'source "$1"; validate_database_name "$2"' _ "$wiki_script" "$1"
}
assert_ok 'Generated disposable Envai name is accepted' validate_name 'wiki_smoke_envai_20261020_ab12cd34'
assert_ok 'Generated disposable FFS name is accepted' validate_name 'wiki_smoke_ffs_20261020_ab12cd34'
assert_fail 'Shared testing database name is rejected by the disposable-name guard' validate_name 'testing'
assert_fail 'Injection-shaped database name is rejected' validate_name 'wiki_smoke_envai_x;drop'

printf 'secret-value-for-permission-test\n' > "$temp/private"
chmod 600 "$temp/private"
printf 'secret-value-for-permission-test\n' > "$temp/public"
chmod 644 "$temp/public"
assert_ok 'Private file mode is accepted' bash -c 'source "$1"; require_private_file "$2" TEST' _ "$wiki_script" "$temp/private"
assert_fail 'Group/world-readable file mode is rejected' bash -c 'source "$1"; require_private_file "$2" TEST' _ "$wiki_script" "$temp/public"

mkdir -p "$temp/H/logs"
: > "$temp/H/php-tests.lock"
wiki_no_optin=$(H="$temp/H" FFS_REPO="$temp/ffs" WIKI_SMOKE_DISPOSABLE_DATABASES= WIKI_SMOKE_DB_ADMIN_USER=sail WIKI_SMOKE_DB_ADMIN_PASSWORD_FILE="$temp/private" bash "$wiki_script" 2>&1 || true)
assert_contains 'Wiki harness requires explicit disposable opt-in' "$wiki_no_optin" 'WIKI_SMOKE_DISPOSABLE_DATABASES=1 is required'
mkdir -p "$temp/ffs/cmd/api" "$temp/ffs/cmd/migrate"
printf 'module fixture\n' > "$temp/ffs/go.mod"
wiki_public_password=$(H="$temp/H" FFS_REPO="$temp/ffs" WIKI_SMOKE_DISPOSABLE_DATABASES=1 WIKI_SMOKE_DB_ADMIN_USER=sail WIKI_SMOKE_DB_ADMIN_PASSWORD_FILE="$temp/public" bash "$wiki_script" 2>&1 || true)
assert_contains 'Wiki harness rejects a group or world readable password file' "$wiki_public_password" 'must not be group or world accessible'

drop_failure=$(bash -c '
    source "$1"
    set +e
    evidence=$(mktemp -d)
    pgsql_svc=pgsql
    db_admin_user=sail
    _c() { case "$*" in *DROP*) printf "drop failed"; return 1 ;; esac; }
    drop_database wiki_smoke_envai_x
    printf "flag=%s\n" "$cleanup_failed"
' _ "$wiki_script" 2>&1)
assert_contains 'Drop failure reports the database may still exist' "$drop_failure" 'may still exist'
assert_contains 'Drop failure marks cleanup as failed' "$drop_failure" 'flag=1'
drop_unknown=$(bash -c '
    source "$1"
    set +e
    evidence=$(mktemp -d)
    pgsql_svc=pgsql
    db_admin_user=sail
    _c() { case "$*" in *DROP*) printf "DROP DATABASE\n" ;; *) printf "1\n" ;; esac; }
    drop_database wiki_smoke_envai_x
    printf "flag=%s\n" "$cleanup_failed"
' _ "$wiki_script" 2>&1)
assert_contains 'Unverified drop does not claim the database is gone' "$drop_unknown" 'could not be verified absent'
assert_contains 'Unverified drop marks cleanup as failed' "$drop_unknown" 'flag=1'
drop_verified=$(bash -c '
    source "$1"
    set +e
    evidence=$(mktemp -d)
    pgsql_svc=pgsql
    db_admin_user=sail
    _c() { case "$*" in *DROP*) printf "DROP DATABASE\n" ;; *) printf "0\n" ;; esac; }
    drop_database wiki_smoke_envai_x
    printf "flag=%s\n" "$cleanup_failed"
' _ "$wiki_script" 2>&1)
assert_contains 'Verified drop reports the database absent' "$drop_verified" 'verified absent'
assert_contains 'Verified drop leaves cleanup clean' "$drop_verified" 'flag=0'

sanitize_check=$(bash -c '
    source "$1"
    db_password=secret-password
    wiki_service_token=secret-service
    wiki_ffs_token=secret-ffs
    envai_dsn=secret-dsn
    ffs_dsn=secret-ffs-dsn
    printf "%s\n" "line secret-password secret-service secret-ffs secret-dsn secret-ffs-dsn" | sanitize_stream
' _ "$wiki_script")
assert_not_contains 'Sanitizer removes the database password' "$sanitize_check" 'secret-password'
assert_not_contains 'Sanitizer removes service tokens' "$sanitize_check" 'secret-service'
assert_not_contains 'Sanitizer removes the data source names' "$sanitize_check" 'secret-dsn'
assert_contains 'Sanitizer leaves a redaction marker' "$sanitize_check" '[redacted]'

mkdir -p "$temp/H/logs"
: > "$temp/H/php-tests.lock"
make_output=$(TEST_DATABASE_URL=supersecret-dsn WIKI_FFS_SERVICE_TOKEN=supersecret-token make -C "$root" -n test-go-pg wiki-smoke 2>&1)
assert_not_contains 'Make dry-run never prints the testing DSN' "$make_output" 'supersecret-dsn'
assert_not_contains 'Make dry-run never prints a service token' "$make_output" 'supersecret-token'
assert_contains 'Make test-go-pg delegates to the guarded script' "$make_output" 'scripts/verification/test-go-pg.sh'
assert_contains 'Make wiki-smoke delegates to the guarded script' "$make_output" 'scripts/wiki-integration/run.sh'

failing_output=$(H="$temp/H" COMPOSE="$temp/missing-compose" GWDEV=gateway-dev TEST_DATABASE_URL='' bash "$go_script" 2>&1 || true)
assert_contains 'Go harness requires an exported testing DSN' "$failing_output" 'Export TEST_DATABASE_URL'
failing_output=$(H="$temp/H" COMPOSE="$temp/missing-compose" GWDEV=gateway-dev TEST_DATABASE_URL='postgres://user:supersecret@localhost:5432/testing' bash "$go_script" 2>&1 || true)
assert_contains 'Go harness rejects localhost before running compose' "$failing_output" 'not localhost or a public host'
assert_not_contains 'Go harness guard output does not echo the password' "$failing_output" 'supersecret'

cat > "$temp/fake-compose" <<'FAKE'
#!/usr/bin/env bash
set -euo pipefail
state=${FAKE_STATE:?}
mkdir -p "$state/argv"
index=$(cat "$state/argv/index" 2>/dev/null || printf 0)
index=$((index + 1))
printf '%s\n' "$index" > "$state/argv/index"
printf '%s\0' "$@" > "$state/argv/$index.argv"
argv_has_adjacent() {
    local left=$1 right=$2
    shift 2
    local -a values=("$@")
    local index
    for ((index = 0; index + 1 < ${#values[@]}; index++)); do
        [[ ${values[index]} == "$left" && ${values[index + 1]} == "$right" ]] && return 0
    done
    return 1
}
if [[ ${1:-} == exec ]]; then
    for arg in "$@"; do
        case $arg in
            'printenv') exit 1 ;;
            'php') printf 'testing'; exit 0 ;;
            'artisan') printf '2026_01_01_000000_create_users_table ... Ran\n'; exit 0 ;;
        esac
    done
    exit 0
fi
if [[ ${1:-} == run ]]; then
    if argv_has_adjacent go test "$@"; then
        argv_has_adjacent -e TEST_DATABASE_URL "$@" || {
            printf 'fake-compose rejected go test without adjacent -e TEST_DATABASE_URL\n' >&2
            exit 1
        }
    fi
    for arg in "$@"; do
        if [[ $arg == *'go env CGO_ENABLED'* ]]; then printf 'race-supported'; exit 0; fi
    done
    printf 'fake-test-ok\n'
    exit 0
fi
exit 1
FAKE
chmod 700 "$temp/fake-compose"
rm -rf "$temp/go-full-argv"
FAKE_STATE="$temp/go-full-argv" H="$temp/H" COMPOSE="$temp/fake-compose" GWDEV=gateway-dev \
    TEST_DATABASE_URL='postgres://user:supersecret@pgsql:5432/testing?sslmode=disable' \
    bash "$go_script" > "$temp/go-run.out" 2>&1 || true
assert_ok 'Full Go harness records structured command argv' test -d "$temp/go-full-argv/argv"
assert_fail 'Full Go harness command construction never puts the DSN password in process arguments' \
    grep -rFq -- 'supersecret' "$temp/go-full-argv"
assert_ok 'Full Go harness forwards TEST_DATABASE_URL by exact adjacent name' \
    argv_has_adjacent_for "$temp/go-full-argv" gateway-dev -e TEST_DATABASE_URL
assert_contains 'Full Go harness exercises the guarded test command' \
    "$(cat "$temp/go-run.out")" 'fake-test-ok'

mkdir -p "$temp/go-H/verification"
: > "$temp/go-H/php-tests.lock"
printf '<?php\n' > "$temp/go-H/verification/provision_runtime_role.php"
: > "$temp/empty"
ln -sf "$temp/private" "$temp/private-link"

assert_ok 'Go private file mode is accepted' \
    bash -c 'source "$1"; require_private_file "$2" TEST' _ "$go_script" "$temp/private"
assert_fail 'Go group/world-readable file mode is rejected' \
    bash -c 'source "$1"; require_private_file "$2" TEST' _ "$go_script" "$temp/public"
assert_fail 'Go missing private file is rejected' \
    bash -c 'source "$1"; require_private_file "$2" TEST' _ "$go_script" "$temp/missing"
assert_fail 'Go empty private file is rejected' \
    bash -c 'source "$1"; require_private_file "$2" TEST' _ "$go_script" "$temp/empty"
assert_fail 'Go symlinked private file is rejected' \
    bash -c 'source "$1"; require_private_file "$2" TEST' _ "$go_script" "$temp/private-link"
assert_fail 'Wiki missing private file is rejected' \
    bash -c 'source "$1"; require_private_file "$2" TEST' _ "$wiki_script" "$temp/missing"
assert_fail 'Wiki empty private file is rejected' \
    bash -c 'source "$1"; require_private_file "$2" TEST' _ "$wiki_script" "$temp/empty"
assert_fail 'Wiki symlinked private file is rejected' \
    bash -c 'source "$1"; require_private_file "$2" TEST' _ "$wiki_script" "$temp/private-link"
assert_fail 'URL with an invalid host label is rejected' validate_url 'postgres://user:pass@bad_host:5432/testing'

validate_ipv4() {
    bash -c 'source "$1"; ipv4_private "$2"' _ "$wiki_script" "$1"
}
assert_ok 'Private RFC1918 address is accepted by the Wiki guard' validate_ipv4 192.168.1.10
assert_fail 'Public IPv4 address is rejected by the Wiki guard' validate_ipv4 8.8.8.8
assert_fail 'IPv4 octet above 255 is rejected by the Wiki guard' validate_ipv4 10.1.2.999
assert_fail 'Non-numeric IPv4 field is rejected by the Wiki guard' validate_ipv4 10.a.2.3
assert_fail 'Port picker fails when every candidate is occupied' \
    bash -c 'source "$1"; _c() { return 0; }; shuf() { printf "20000\n"; }; pick_port' _ "$wiki_script"

stop_slow=$(bash -c '
    source "$1"
    log=$(mktemp)
    _c() {
        case "$*" in
            *"cat /tmp/fake.pid"*) printf "123\n" ;;
            *"/proc/"*) printf "marker\n" ;;
            *"kill -TERM"*) printf "TERM\n" >> "$log" ;;
            *"kill -0"*) printf "ALIVE\n" >> "$log" ;;
            *"kill -KILL"*) printf "KILL\n" >> "$log" ;;
        esac
        return 0
    }
    sleep() { :; }
    stop_process /tmp/fake.pid marker
    cat "$log"
' _ "$wiki_script")
assert_contains 'Stop process sends TERM before waiting' "$stop_slow" 'TERM'
assert_contains 'Stop process escalates to KILL after the wait' "$stop_slow" 'KILL'

set +e
cleanup_box_rm_output=$(bash -c '
    source "$1"
    evidence=$(mktemp -d)
    box=/tmp/wiki-smoke-cleanup
    dump_container_file() { :; }
    stop_process() { :; }
    _c() { case "$*" in *"rm -rf"*) return 1 ;; *) return 0 ;; esac; }
    cleanup
' _ "$wiki_script" 2>&1)
cleanup_box_rm_status=$?
cleanup_box_still_output=$(bash -c '
    source "$1"
    evidence=$(mktemp -d)
    box=/tmp/wiki-smoke-cleanup
    dump_container_file() { :; }
    stop_process() { :; }
    _c() { case "$*" in *"test ! -e"*) return 1 ;; *) return 0 ;; esac; }
    cleanup
' _ "$wiki_script" 2>&1)
cleanup_box_still_status=$?
cleanup_work_output=$(bash -c '
    source "$1"
    evidence=$(mktemp -d)
    work=$(mktemp -d)
    rm() { return 1; }
    cleanup
' _ "$wiki_script" 2>&1)
cleanup_work_status=$?
set -e
assert_contains 'Cleanup reports an unremovable container directory' "$cleanup_box_rm_output" 'run artifacts could not be removed'
assert_eq 'Cleanup fails when the container directory cannot be removed' 1 "$cleanup_box_rm_status"
assert_contains 'Cleanup reports container artifacts that remain after removal' "$cleanup_box_still_output" 'run artifacts still exist after removal'
assert_eq 'Cleanup fails when container artifacts remain' 1 "$cleanup_box_still_status"
assert_contains 'Cleanup reports an unremovable local run directory' "$cleanup_work_output" 'local run directory could not be removed'
assert_eq 'Cleanup fails when the local run directory cannot be removed' 1 "$cleanup_work_status"

cat > "$temp/fake-go-compose" <<'FAKE'
#!/usr/bin/env bash
set -euo pipefail
mode=${FAKE_GO_MODE:-ok}
state=${FAKE_STATE:?}
mkdir -p "$state/argv"
index=$(cat "$state/argv/index" 2>/dev/null || printf 0)
index=$((index + 1))
printf '%s\n' "$index" > "$state/argv/index"
printf '%s\0' "$@" > "$state/argv/$index.argv"
argv_has_adjacent() {
    local left=$1 right=$2
    shift 2
    local -a values=("$@")
    local index
    for ((index = 0; index + 1 < ${#values[@]}; index++)); do
        [[ ${values[index]} == "$left" && ${values[index + 1]} == "$right" ]] && return 0
    done
    return 1
}
if [[ ${1:-} == exec ]]; then
    shift
    case " $* " in
        *' printenv DB_URL '*)
            if [[ $mode == db-url-bad ]]; then printf 'postgres://user:pass@localhost:5432/testing\n'; fi
            exit 0
            ;;
    esac
    if [[ $* == *'test ! -e /var/www/html/bootstrap/cache/config.php'* && $mode == cache-exists ]]; then exit 1; fi
    if [[ $* == *'test -f /var/scripts/scenario-testing/provision-role.php'* && $mode == runtime-mount-missing ]]; then exit 1; fi
    if [[ $* == *'php -r '* ]]; then
        if [[ $mode == actual-db-bad ]]; then printf 'production\n'; else printf 'testing\n'; fi
        exit 0
    fi
    if [[ $* == *'migrate:status'* ]]; then
        if [[ $mode == migration-fail ]]; then exit 1; fi
        if [[ $mode == pending ]]; then printf '  Pending\n'; else printf '  Ran\n'; fi
        exit 0
    fi
    exit 0
fi
if [[ ${1:-} == run ]]; then
    if argv_has_adjacent go test "$@"; then
        argv_has_adjacent -e TEST_DATABASE_URL "$@" || {
            printf 'fake-go-compose rejected go test without adjacent -e TEST_DATABASE_URL\n' >&2
            exit 1
        }
    fi
    case " $* " in
        *'go env CGO_ENABLED'*)
            if [[ $mode != no-race ]]; then printf 'race-supported\n'; fi
            exit 0
            ;;
    esac
    if [[ $mode == go-test-fail ]]; then printf 'fake-test-fail\n'; exit 7; fi
    printf 'fake-test-ok\n'
    exit 0
fi
exit 1
FAKE
chmod 700 "$temp/fake-go-compose"

go_branch() {
    local mode=$1
    shift
    rm -rf "$temp/go-branch-argv"
    env FAKE_GO_MODE="$mode" FAKE_STATE="$temp/go-branch-argv" \
        H="$temp/go-H" COMPOSE="$temp/fake-go-compose" GWDEV=gateway-dev \
        TEST_DATABASE_URL='postgres://user:pass@pgsql:5432/testing?sslmode=disable' \
        "$@" bash "$go_script" 2>&1 || true
}

go_db_url=$(go_branch ok DB_URL='postgres://user:pass@localhost:5432/testing')
assert_contains 'Go harness rejects a DB_URL override that points at localhost' "$go_db_url" 'DB_URL must target the dedicated testing database'
go_database_url=$(go_branch ok DATABASE_URL='postgres://user:pass@localhost:5432/testing')
assert_contains 'Go harness rejects a DATABASE_URL override that points at localhost' "$go_database_url" 'DATABASE_URL must target the dedicated testing database'
go_runtime_bad=$(go_branch ok TEST_DATABASE_RUNTIME_URL='postgres://user:pass@localhost:5432/testing')
assert_contains 'Go harness rejects a localhost runtime URL' "$go_runtime_bad" 'TEST_DATABASE_RUNTIME_URL must target the dedicated testing database'
go_runtime_private=$(go_branch cache-exists TEST_DATABASE_RUNTIME_URL='postgres://user:pass@10.89.77.2:5432/testing')
assert_contains 'Go harness accepts a private runtime URL and reaches the cache guard' "$go_runtime_private" 'cached Laravel configuration'
go_admin_bad=$(go_branch ok TEST_DATABASE_RUNTIME_ADMIN_URL='postgres://user:pass@pgbouncer:6432/testing')
assert_contains 'Go harness requires the pgbouncer administration database' "$go_admin_bad" 'pgbouncer administration database'
go_admin_ok=$(go_branch cache-exists TEST_DATABASE_RUNTIME_ADMIN_URL='postgres://user:pass@pgbouncer:6432/pgbouncer')
assert_contains 'Go harness accepts the pgbouncer administration database' "$go_admin_ok" 'cached Laravel configuration'
go_admin_private=$(go_branch cache-exists TEST_DATABASE_RUNTIME_ADMIN_URL='postgres://user:pass@10.89.77.2:5432/pgbouncer')
assert_contains 'Go harness accepts a private administration database address' "$go_admin_private" 'cached Laravel configuration'
go_evidence=$(go_branch cache-exists GO_PG_EVIDENCE_DIR="$temp/go-new-evidence")
assert_contains 'Go harness reaches the cache guard with a new evidence directory' "$go_evidence" 'cached Laravel configuration'
assert_ok 'Go harness creates a missing evidence directory' test -d "$temp/go-new-evidence"
go_cache=$(go_branch cache-exists)
assert_contains 'Go harness refuses a cached Laravel configuration' "$go_cache" 'Remove the cached Laravel configuration'
go_container_url=$(go_branch db-url-bad)
assert_contains 'Go harness refuses a container DB_URL override' "$go_container_url" 'The control-plane DB_URL overrides the testing database'
go_no_race=$(go_branch no-race)
assert_contains 'Go harness refuses a toolchain without race support' "$go_no_race" 'does not support the required -race build'
go_migration_fail=$(go_branch migration-fail)
assert_contains 'Go harness refuses an unreachable migration state' "$go_migration_fail" 'not migrated or not reachable'
go_pending=$(go_branch pending)
assert_contains 'Go harness refuses pending migrations' "$go_pending" 'pending migrations'
go_host_guard=$(go_branch ok TEST_DATABASE_URL='postgres://user:pass@foo:5432/testing')
assert_contains 'Go harness requires a compose service or private testing address' "$go_host_guard" 'must use the pgsql compose service or a private address'
go_runtime_host_guard=$(go_branch ok TEST_DATABASE_RUNTIME_URL='postgres://user:pass@foo:5432/testing')
assert_contains 'Go harness requires a compose service or private runtime address' "$go_runtime_host_guard" 'must use the pgbouncer compose service or a private address'
go_admin_host_guard=$(go_branch ok TEST_DATABASE_RUNTIME_ADMIN_URL='postgres://user:pass@foo:5432/pgbouncer')
assert_contains 'Go harness requires a compose service or private administration address' "$go_admin_host_guard" 'must use the pgbouncer compose service or a private address'
go_runtime_mount=$(go_branch runtime-mount-missing TEST_DATABASE_RUNTIME_URL='postgres://user:pass@pgbouncer:6432/testing' TEST_DATABASE_RUNTIME_PASSWORD_FILE="$temp/private")
assert_contains 'Go harness refuses runtime provisioning without the private mount' "$go_runtime_mount" 'requires the private H compose harness mount'
go_runtime_role=$(go_branch ok TEST_DATABASE_RUNTIME_URL='postgres://user:pass@pgbouncer:6432/testing' TEST_DATABASE_RUNTIME_PASSWORD_FILE="$temp/private")
assert_contains 'Go harness provisions the runtime role before testing' "$go_runtime_role" 'fake-test-ok'
assert_ok 'Go harness passes the runtime password by exact adjacent name' \
    argv_has_adjacent_for "$temp/go-branch-argv" control-plane -e RUNTIME_DB_PASSWORD
assert_fail 'Go harness never prints the runtime password' \
    grep -rFq -- 'secret-value-for-permission-test' "$temp/go-branch-argv"
rm -rf "$temp/go-make-argv"
go_make_output=$(TEST_DATABASE_URL='postgres://user:pass@pgsql:5432/testing?sslmode=disable' FAKE_GO_MODE=ok \
    FAKE_STATE="$temp/go-make-argv" GO_PG_PACKAGES='./internal/wiki/' \
    make -C "$root" H="$temp/go-H" COMPOSE="$temp/fake-go-compose" GWDEV=gateway-dev test-go-pg 2>&1 || true)
assert_contains 'Make test-go-pg runs the guarded Go harness' "$go_make_output" 'fake-test-ok'
assert_ok 'Go harness forwards an explicit package selection' \
    argv_has_token_for "$temp/go-make-argv" gateway-dev './internal/wiki/'
assert_fail 'Go harness does not add the default package set when packages are explicit' \
    argv_has_token_for "$temp/go-make-argv" gateway-dev './internal/orchestrator/'
rm -rf "$temp/go-fail-argv"
if go_fail_output=$(FAKE_GO_MODE=go-test-fail FAKE_STATE="$temp/go-fail-argv" H="$temp/go-H" \
    COMPOSE="$temp/fake-go-compose" GWDEV=gateway-dev \
    TEST_DATABASE_URL='postgres://user:pass@pgsql:5432/testing?sslmode=disable' \
    bash "$go_script" 2>&1); then
    go_fail_status=0
else
    go_fail_status=$?
fi
assert_eq 'Go harness propagates a failing test suite status' 7 "$go_fail_status"
assert_contains 'Go harness forwards the failing test output' "$go_fail_output" 'fake-test-fail'

go_mutant_dir="$temp/go-forwarding-mutant"
mkdir -p "$go_mutant_dir"
chmod 700 "$go_mutant_dir"
sed 's/TEST_DATABASE_URL/WRONG_DATABASE_URL/g' "$go_script" > "$go_mutant_dir/test-go-pg.sh"
chmod 700 "$go_mutant_dir/test-go-pg.sh"
mkdir -p "$temp/go-negative-H"
: > "$temp/go-negative-H/php-tests.lock"
rm -rf "$temp/go-negative-argv"
set +e
go_negative_output=$(env -u TEST_DATABASE_URL FAKE_GO_MODE=ok FAKE_STATE="$temp/go-negative-argv" \
    H="$temp/go-negative-H" COMPOSE="$temp/fake-go-compose" GWDEV=gateway-dev \
    WRONG_DATABASE_URL='postgres://user:pass@pgsql:5432/testing?sslmode=disable' \
    bash "$go_mutant_dir/test-go-pg.sh" 2>&1)
go_negative_status=$?
set -e
assert_eq 'Go forwarding mutant is rejected when only the wrong variable is set' 1 "$go_negative_status"
assert_contains 'Go forwarding mutant rejection names the exact forwarded variable' \
    "$go_negative_output" 'fake-go-compose rejected go test without adjacent -e TEST_DATABASE_URL'

cat > "$temp/fake-wiki-compose" <<'FAKE'
#!/usr/bin/env bash
set -euo pipefail
state=${FAKE_STATE:?}
mkdir -p "$state/argv"
index=$(cat "$state/argv/index" 2>/dev/null || printf 0)
index=$((index + 1))
printf '%s\n' "$index" > "$state/argv/index"
printf '%s\0' "$@" > "$state/argv/$index.argv"
argv_has_adjacent() {
    local left=$1 right=$2
    shift 2
    local -a values=("$@")
    local index
    for ((index = 0; index + 1 < ${#values[@]}; index++)); do
        [[ ${values[index]} == "$left" && ${values[index + 1]} == "$right" ]] && return 0
    done
    return 1
}
mode=${1:-}
shift || true

read_box() { cat "$state/box" 2>/dev/null || true; }
record_box() { printf '%s\n' "$1" > "$state/box"; : > "$state/box_created"; }

parse_exec() {
    while [[ $# -gt 0 ]]; do
        case $1 in
            -T|-d|--rm|--no-deps) shift ;;
            -e|-v) shift; [[ $# -gt 0 ]] && shift ;;
            --) shift; break ;;
            -*) shift ;;
            *) break ;;
        esac
    done
    service=${1:-}
    shift || true
    cmd=("$@")
}

handle_control_plane() {
    local first=${cmd[0]:-}
    local joined=${cmd[*]:-}
    case $first in
        test)
            if [[ $joined == *'test -d /var/www/html/vendor'* && ${FAKE_VENDOR:-1} == 0 ]]; then return 1; fi
            if [[ $joined == *'test ! -e /var/www/html/bootstrap/cache/config.php'* && ${FAKE_CACHE:-0} == 1 ]]; then return 1; fi
            if [[ $joined == *'test ! -e /tmp/wiki-smoke-'* && ${FAKE_BOX_REMAINS:-0} == 1 && -f $state/box_created ]]; then
                return 1
            fi
            return 0
            ;;
        getent)
            if [[ ${FAKE_GETENT_FAIL:-0} == 1 ]]; then return 1; fi
            printf '10.89.77.2  pgsql\n'
            return 0
            ;;
        printenv)
            if [[ ${FAKE_DB_URL:-0} == 1 ]]; then printf 'postgres://user:pass@localhost:5432/testing\n'; fi
            return 0
            ;;
        php)
            if [[ $joined == *artisan* && ${FAKE_MIGRATE_FAIL:-0} == 1 ]]; then return 1; fi
            if [[ $joined == *fixtures.php* && ${FAKE_FIXTURE_FAIL:-0} == 1 ]]; then return 1; fi
            if [[ $joined == *' -r '* ]]; then
                printf '%s\n' "${DB_DATABASE:-}"
            elif [[ $joined == *artisan* ]]; then
                printf '  2026_01_01_000000_create_users_table ....................... Ran\n'
            fi
            return 0
            ;;
        cat)
            case ${cmd[1]:-} in
                *ffs.log) printf 'fake ffs log\n' ;;
                *laravel.log) printf 'fake laravel log\n' ;;
                *ffs.pid) printf '4242\n' ;;
                *laravel.pid) printf '4343\n' ;;
            esac
            return 0
            ;;
        mkdir)
            record_box "${cmd[${#cmd[@]}-1]}"
            return 0
            ;;
        chmod)
            return 0
            ;;
        rm)
            if [[ ${FAKE_RM_FAIL:-0} == 1 ]]; then return 1; fi
            return 0
            ;;
        kill)
            if [[ ${cmd[1]:-} == -0 ]]; then
                if [[ ${FAKE_STOP_ALIVE:-0} == 1 ]]; then return 0; fi
                return 1
            fi
            return 0
            ;;
        bash)
            return 1
            ;;
        *ffs-migrate)
            if [[ ${FAKE_FFS_MIGRATE_FAIL:-0} == 1 ]]; then return 1; fi
            return 0
            ;;
        sh)
            if [[ $joined == *'/proc/'*'cmdline'* ]]; then
                local pid=${cmd[4]:-}
                local box
                box=$(read_box)
                if [[ $pid == 4242 ]]; then
                    printf '%s\n' "$box/ffs-api"
                elif [[ $pid == 4343 ]]; then
                    printf 'php -S 127.0.0.1:%s\n' "$(cat "$state/cp_port" 2>/dev/null || printf 0)"
                fi
                return 0
            fi
            if [[ $joined == *curl* ]]; then
                [[ ${FAKE_READY:-1} == 1 ]]
                return
            fi
            if [[ $joined == *'echo $$'* ]]; then
                if [[ ${cmd[3]:-} == _ ]]; then
                    printf '%s\n' "${cmd[4]:-}" > "$state/cp_port"
                    record_box "$(dirname "${cmd[5]:-x}")"
                else
                    record_box "$(dirname "${cmd[3]:-x}")"
                fi
                return 0
            fi
            return 0
            ;;
    esac
    return 0
}

handle_pgsql() {
    local joined=${cmd[*]:-}
    case ${cmd[0]:-} in
        pg_isready)
            if [[ ${FAKE_PGSQL_READY:-1} == 0 ]]; then return 1; fi
            return 0
            ;;
        psql)
            if [[ $joined == *'SELECT current_user'* ]]; then
                if [[ ${FAKE_ADMIN_FAIL:-0} == 1 ]]; then return 1; fi
                printf '%s\n' "${WIKI_SMOKE_DB_ADMIN_USER:-sail}"
            elif [[ $joined == *'SELECT count(*) FROM pg_database WHERE datname IN'* ]]; then
                if [[ ${FAKE_INSPECT_FAIL:-0} == 1 ]]; then return 1; fi
                printf '0\n'
            elif [[ $joined == *'SELECT count(*) FROM pg_database WHERE datname ='* ]]; then
                if [[ ${FAKE_DROP_UNVERIFIED:-0} == 1 ]]; then printf '1\n'; else printf '0\n'; fi
            elif [[ $joined == *'information_schema.tables'* ]]; then
                if [[ ${FAKE_TABLE_FAIL:-} == laravel && $joined == *wiki_smoke_envai_* ]]; then return 1; fi
                if [[ ${FAKE_TABLE_FAIL:-} == ffs && $joined == *wiki_smoke_ffs_* ]]; then return 1; fi
                printf '5\n'
            elif [[ $joined == *'CREATE DATABASE'* ]]; then
                if [[ ${FAKE_CREATE_FAIL:-} == 1 || ${FAKE_CREATE_FAIL:-} == envai && $joined == *wiki_smoke_envai_* || ${FAKE_CREATE_FAIL:-} == ffs && $joined == *wiki_smoke_ffs_* ]]; then
                    return 1
                fi
                printf 'CREATE DATABASE\n'
            elif [[ $joined == *'DROP DATABASE'* ]]; then
                if [[ ${FAKE_DROP_FAIL:-0} == 1 ]]; then return 1; fi
                printf 'DROP DATABASE\n'
            fi
            return 0
            ;;
    esac
    return 0
}

handle_run() {
    local outdir=""
    local index=1
    local -a args=("$@")
    while (( index < ${#args[@]} )); do
        if [[ ${args[$index]} == -v ]]; then
            local mount=${args[$((index + 1))]:-}
            if [[ $mount == *:/out ]]; then outdir=${mount%%:*}; fi
            index=$((index + 2))
        else
            index=$((index + 1))
        fi
    done
    local joined=${args[*]:-}
    if [[ -n $outdir ]]; then
        mkdir -p "$outdir"
        if [[ $joined == *'go build'* && ${FAKE_BUILD_FAIL:-0} != 1 ]]; then
            printf '#!/usr/bin/env bash\nexit 0\n' > "$outdir/ffs-api"
            printf '#!/usr/bin/env bash\nexit 0\n' > "$outdir/ffs-migrate"
            chmod 700 "$outdir/ffs-api" "$outdir/ffs-migrate"
        elif [[ $joined == *'go test -c'* && ${FAKE_BUILD_FAIL:-0} != 1 && ${FAKE_TEST_BUILD_FAIL:-0} != 1 ]]; then
            printf '#!/usr/bin/env bash\nexit 0\n' > "$outdir/wiki-smoke.test"
            chmod 700 "$outdir/wiki-smoke.test"
        fi
    fi
    if [[ ${FAKE_BUILD_FAIL:-0} == 1 ]]; then return 1; fi
    if [[ ${FAKE_TEST_BUILD_FAIL:-0} == 1 && $joined == *'go test -c'* ]]; then return 1; fi
    printf 'fake-run-ok\n'
    return 0
}

case $mode in
    exec)
        parse_exec "$@"
        if [[ ${cmd[0]:-} == *'/wiki-smoke.test' ]]; then
            argv_has_adjacent -e TEST_DATABASE_URL "$@" || {
                printf 'fake-wiki-compose rejected wiki-smoke.test without adjacent -e TEST_DATABASE_URL\n' >&2
                exit 1
            }
        fi
        if [[ ${cmd[0]:-} == *'/ffs-migrate' || (${cmd[0]:-} == sh && ${cmd[3]:-} == *'/ffs-api') ]]; then
            argv_has_adjacent -e POSTGRES_DSN "$@" || {
                printf 'fake-wiki-compose rejected ffs-migrate without adjacent -e POSTGRES_DSN\n' >&2
                exit 1
            }
        fi
        case ${service:-} in
            pgsql|postgres) handle_pgsql ;;
            control-plane) handle_control_plane ;;
            *) exit 1 ;;
        esac
        ;;
    run)
        handle_run "$@"
        ;;
    cp)
        exit 0
        ;;
    *)
        exit 1
        ;;
esac
FAKE
chmod 700 "$temp/fake-wiki-compose"

mkdir -p "$temp/wiki-H" "$temp/wiki-state"
: > "$temp/wiki-H/php-tests.lock"
rm -rf "$temp/wiki-state/argv"
if wiki_make_output=$(WIKI_SMOKE_DISPOSABLE_DATABASES=1 WIKI_SMOKE_DB_ADMIN_USER=sail \
    WIKI_SMOKE_DB_ADMIN_PASSWORD_FILE="$temp/private" FAKE_STATE="$temp/wiki-state" \
    make -C "$root" H="$temp/wiki-H" FFS_REPO="$temp/ffs" COMPOSE="$temp/fake-wiki-compose" \
    GWDEV=gateway-dev wiki-smoke 2>&1); then
    wiki_make_status=0
else
    wiki_make_status=$?
fi
assert_eq 'Make wiki-smoke runs the guarded Wiki harness to completion' 0 "$wiki_make_status"
assert_contains 'Full Wiki harness produces evidence' "$wiki_make_output" 'evidence:'
assert_ok 'Full Wiki harness creates its evidence root' test -d "$temp/wiki-H/logs"
assert_ok 'Full Wiki harness records structured command argv' test -d "$temp/wiki-state/argv"
assert_fail 'Full Wiki harness command construction never puts the database password in process arguments' \
    grep -rFq -- 'secret-value-for-permission-test' "$temp/wiki-state"
assert_ok 'Full Wiki harness forwards PGPASSWORD by exact adjacent name' \
    argv_has_adjacent_for "$temp/wiki-state" pgsql -e PGPASSWORD
assert_ok 'Full Wiki harness forwards the Envai DSN by exact adjacent name' \
    argv_has_adjacent_for "$temp/wiki-state" wiki-smoke.test -e TEST_DATABASE_URL
assert_ok 'Full Wiki harness forwards the FFS DSN to the migrator by exact adjacent name' \
    argv_has_adjacent_for "$temp/wiki-state" ffs-migrate -e POSTGRES_DSN
assert_ok 'Full Wiki harness forwards the FFS DSN to the API by exact adjacent name' \
    argv_has_adjacent_for "$temp/wiki-state" ffs-api -e POSTGRES_DSN
assert_ok 'Full Wiki harness forwards the service token by exact adjacent name' \
    argv_has_adjacent_for "$temp/wiki-state" fixtures.php -e WIKI_SERVICE_TOKEN
assert_not_contains 'Full Wiki harness never echoes the database password in output' "$wiki_make_output" 'secret-value-for-permission-test'

for wiki_mutation in wrong missing; do
    wiki_mutant_dir="$temp/wiki-forwarding-mutant-$wiki_mutation"
    wiki_negative_H="$temp/wiki-negative-$wiki_mutation-H"
    wiki_negative_state="$temp/wiki-negative-$wiki_mutation-state"
    mkdir -p "$wiki_mutant_dir" "$wiki_negative_H" "$wiki_negative_state"
    chmod 700 "$wiki_mutant_dir"
    case $wiki_mutation in
        wrong) sed 's/-e POSTGRES_DSN/-e WRONG_DSN/g' "$wiki_script" > "$wiki_mutant_dir/run.sh" ;;
        missing) sed 's/ -e POSTGRES_DSN//g' "$wiki_script" > "$wiki_mutant_dir/run.sh" ;;
    esac
    cp "$root/scripts/wiki-integration/fixtures.php" "$wiki_mutant_dir/fixtures.php"
    chmod 700 "$wiki_mutant_dir/run.sh" "$wiki_mutant_dir/fixtures.php"
    : > "$wiki_negative_H/php-tests.lock"
    set +e
    wiki_negative_output=$(H="$wiki_negative_H" FFS_REPO="$temp/ffs" \
        WIKI_SMOKE_DISPOSABLE_DATABASES=1 WIKI_SMOKE_DB_ADMIN_USER=sail \
        WIKI_SMOKE_DB_ADMIN_PASSWORD_FILE="$temp/private" WIKI_SMOKE_COMPOSE="$temp/fake-wiki-compose" \
        FAKE_STATE="$wiki_negative_state" bash "$wiki_mutant_dir/run.sh" 2>&1)
    wiki_negative_status=$?
    set -e
    assert_eq "Wiki forwarding mutant $wiki_mutation is rejected" 1 "$wiki_negative_status"
    assert_ok "Wiki forwarding mutant $wiki_mutation records the exact forwarded FFS variable rejection" \
        grep -rFq -- 'fake-wiki-compose rejected ffs-migrate without adjacent -e POSTGRES_DSN' "$wiki_negative_H/logs"
done

mkdir -p "$temp/fastbin"
printf '#!/usr/bin/env bash\nexit 0\n' > "$temp/fastbin/sleep"
chmod 700 "$temp/fastbin/sleep"
mkdir -p "$temp/wiki-ready-H" "$temp/wiki-ready-state"
: > "$temp/wiki-ready-H/php-tests.lock"
rm -rf "$temp/wiki-ready-state/argv"
if wiki_ready_output=$(PATH="$temp/fastbin:$PATH" H="$temp/wiki-ready-H" FFS_REPO="$temp/ffs" \
    WIKI_SMOKE_DISPOSABLE_DATABASES=1 WIKI_SMOKE_DB_ADMIN_USER=sail \
    WIKI_SMOKE_DB_ADMIN_PASSWORD_FILE="$temp/private" WIKI_SMOKE_COMPOSE="$temp/fake-wiki-compose" \
    FAKE_STATE="$temp/wiki-ready-state" FAKE_READY=0 bash "$wiki_script" 2>&1); then
    wiki_ready_status=0
else
    wiki_ready_status=$?
fi
assert_eq 'Wiki harness fails when the smoke servers never become healthy' 1 "$wiki_ready_status"
assert_contains 'Readiness failure names the unhealthy servers' "$wiki_ready_output" 'did not become healthy'

for cleanup_name in dropfail unknown rmfail boxremain; do
    mkdir -p "$temp/wiki-$cleanup_name-state" "$temp/wiki-$cleanup_name-H"
    rm -rf "$temp/wiki-$cleanup_name-state/argv"
    : > "$temp/wiki-$cleanup_name-H/php-tests.lock"
done
if wiki_drop_fail_output=$(FAKE_DROP_FAIL=1 H="$temp/wiki-dropfail-H" FFS_REPO="$temp/ffs" \
    WIKI_SMOKE_DISPOSABLE_DATABASES=1 WIKI_SMOKE_DB_ADMIN_USER=sail \
    WIKI_SMOKE_DB_ADMIN_PASSWORD_FILE="$temp/private" WIKI_SMOKE_COMPOSE="$temp/fake-wiki-compose" \
    FAKE_STATE="$temp/wiki-dropfail-state" bash "$wiki_script" 2>&1); then
    wiki_drop_fail_status=0
else
    wiki_drop_fail_status=$?
fi
assert_eq 'Wiki cleanup reports a failed database drop' 1 "$wiki_drop_fail_status"
assert_contains 'Failed database drop warns that the database may remain' "$wiki_drop_fail_output" 'may still exist'
if wiki_drop_unknown_output=$(FAKE_DROP_UNVERIFIED=1 H="$temp/wiki-unknown-H" FFS_REPO="$temp/ffs" \
    WIKI_SMOKE_DISPOSABLE_DATABASES=1 WIKI_SMOKE_DB_ADMIN_USER=sail \
    WIKI_SMOKE_DB_ADMIN_PASSWORD_FILE="$temp/private" WIKI_SMOKE_COMPOSE="$temp/fake-wiki-compose" \
    FAKE_STATE="$temp/wiki-unknown-state" bash "$wiki_script" 2>&1); then
    wiki_drop_unknown_status=0
else
    wiki_drop_unknown_status=$?
fi
assert_eq 'Wiki cleanup fails when a dropped database is still visible' 1 "$wiki_drop_unknown_status"
assert_contains 'Unverified database drop does not claim the database is gone' "$wiki_drop_unknown_output" 'could not be verified absent'
if wiki_rm_output=$(FAKE_RM_FAIL=1 H="$temp/wiki-rmfail-H" FFS_REPO="$temp/ffs" \
    WIKI_SMOKE_DISPOSABLE_DATABASES=1 WIKI_SMOKE_DB_ADMIN_USER=sail \
    WIKI_SMOKE_DB_ADMIN_PASSWORD_FILE="$temp/private" WIKI_SMOKE_COMPOSE="$temp/fake-wiki-compose" \
    FAKE_STATE="$temp/wiki-rmfail-state" bash "$wiki_script" 2>&1); then
    wiki_rm_status=0
else
    wiki_rm_status=$?
fi
assert_eq 'Wiki cleanup fails when run artifacts cannot be removed' 1 "$wiki_rm_status"
assert_contains 'Wiki cleanup reports unremovable run artifacts' "$wiki_rm_output" 'run artifacts could not be removed'
if wiki_box_output=$(FAKE_BOX_REMAINS=1 H="$temp/wiki-boxremain-H" FFS_REPO="$temp/ffs" \
    WIKI_SMOKE_DISPOSABLE_DATABASES=1 WIKI_SMOKE_DB_ADMIN_USER=sail \
    WIKI_SMOKE_DB_ADMIN_PASSWORD_FILE="$temp/private" WIKI_SMOKE_COMPOSE="$temp/fake-wiki-compose" \
    FAKE_STATE="$temp/wiki-boxremain-state" bash "$wiki_script" 2>&1); then
    wiki_box_status=0
else
    wiki_box_status=$?
fi
assert_eq 'Wiki cleanup fails when run artifacts remain' 1 "$wiki_box_status"
assert_contains 'Wiki cleanup reports artifacts that remain' "$wiki_box_output" 'run artifacts still exist after removal'

mkdir -p "$temp/ffs-broken"
printf 'module fixture\n' > "$temp/ffs-broken/go.mod"
mkdir -p "$temp/wiki-structure-H" "$temp/wiki-service-H" "$temp/wiki-podman-H"
: > "$temp/wiki-structure-H/php-tests.lock"
: > "$temp/wiki-service-H/php-tests.lock"
: > "$temp/wiki-podman-H/php-tests.lock"
wiki_structure_output=$(H="$temp/wiki-structure-H" FFS_REPO="$temp/ffs-broken" \
    WIKI_SMOKE_DISPOSABLE_DATABASES=1 WIKI_SMOKE_DB_ADMIN_USER=sail \
    WIKI_SMOKE_DB_ADMIN_PASSWORD_FILE="$temp/private" WIKI_SMOKE_COMPOSE="$temp/fake-wiki-compose" \
    bash "$wiki_script" 2>&1 || true)
assert_contains 'Wiki harness requires the reviewed FFS checkout layout' "$wiki_structure_output" 'must contain go.mod, cmd/api and cmd/migrate'
wiki_service_output=$(H="$temp/wiki-service-H" FFS_REPO="$temp/ffs" \
    WIKI_SMOKE_DISPOSABLE_DATABASES=1 WIKI_SMOKE_DB_ADMIN_USER=sail \
    WIKI_SMOKE_DB_ADMIN_PASSWORD_FILE="$temp/private" WIKI_SMOKE_COMPOSE="$temp/fake-wiki-compose" \
    WIKI_SMOKE_PGSQL_SERVICE=localhost bash "$wiki_script" 2>&1 || true)
assert_contains 'Wiki harness requires an internal pgsql service name' "$wiki_service_output" 'must be an internal compose service name'
mkdir -p "$temp/fakepodman"
printf '#!/usr/bin/env bash\nprintf "%%s\\n" "$*" >> "$FAKE_PODMAN_LOG"\nexit 1\n' > "$temp/fakepodman/podman"
chmod 700 "$temp/fakepodman/podman"
: > "$temp/podman.log"
wiki_podman_output=$(PATH="$temp/fakepodman:$PATH" FAKE_PODMAN_LOG="$temp/podman.log" \
    H="$temp/wiki-podman-H" FFS_REPO="$temp/ffs" WIKI_SMOKE_DISPOSABLE_DATABASES=1 \
    WIKI_SMOKE_DB_ADMIN_USER=sail WIKI_SMOKE_DB_ADMIN_PASSWORD_FILE="$temp/private" \
    bash "$wiki_script" 2>&1 || true)
assert_contains 'Wiki harness falls back to podman compose when COMPOSE is unset' "$wiki_podman_output" 'The pgsql service is not running'
assert_contains 'Wiki harness detects podman as the compose command' "$(cat "$temp/podman.log")" 'compose exec'

run_wiki_guard() {
    local name=$1 needle=$2
    shift 2
    local directory="$temp/wiki-guard-$name" state="$temp/wiki-guard-$name-state"
    mkdir -p "$directory" "$state"
    : > "$directory/php-tests.lock"
    rm -rf "$state/argv"
    if wiki_guard_output=$(env H="$directory" FFS_REPO="$temp/ffs" WIKI_SMOKE_DISPOSABLE_DATABASES=1 \
        WIKI_SMOKE_DB_ADMIN_USER=sail WIKI_SMOKE_DB_ADMIN_PASSWORD_FILE="$temp/private" \
        WIKI_SMOKE_COMPOSE="$temp/fake-wiki-compose" FAKE_STATE="$state" "$@" bash "$wiki_script" 2>&1); then
        wiki_guard_status=0
    else
        wiki_guard_status=$?
    fi
    assert_eq "Wiki guard $name exits non-zero" 1 "$wiki_guard_status"
    assert_contains "Wiki guard $name reports its cause" "$wiki_guard_output" "$needle"
}
run_wiki_guard pgsql 'The pgsql service is not running' FAKE_PGSQL_READY=0
run_wiki_guard vendor 'control-plane Composer dependencies are missing' FAKE_VENDOR=0
run_wiki_guard getent 'The pgsql compose service is not resolvable' FAKE_GETENT_FAIL=1
run_wiki_guard admin 'The database administrator connection failed' FAKE_ADMIN_FAIL=1
run_wiki_guard inspect 'Unable to inspect disposable database names' FAKE_INSPECT_FAIL=1
run_wiki_guard createenvai 'Unable to create the disposable Envai database' FAKE_CREATE_FAIL=envai
run_wiki_guard createffs 'Unable to create the disposable FFS database' FAKE_CREATE_FAIL=ffs
run_wiki_guard build 'The external FFS checkout did not build' FAKE_BUILD_FAIL=1
run_wiki_guard ffsmigrate 'FFS migrations failed on the disposable database' FAKE_FFS_MIGRATE_FAIL=1
run_wiki_guard dburl 'The control-plane DB_URL override is not permitted' FAKE_DB_URL=1
run_wiki_guard cache 'Remove the cached Laravel configuration' FAKE_CACHE=1
run_wiki_guard migrate 'Laravel migrations failed on the disposable Envai database' FAKE_MIGRATE_FAIL=1
run_wiki_guard tablelaravel 'Unable to verify the Laravel disposable database schema' FAKE_TABLE_FAIL=laravel
run_wiki_guard tableffs 'Unable to verify the FFS disposable database schema' FAKE_TABLE_FAIL=ffs
run_wiki_guard fixture 'The Laravel smoke fixture failed' FAKE_FIXTURE_FAIL=1
run_wiki_guard testbuild 'The Go smoke test binary did not build' FAKE_TEST_BUILD_FAIL=1

if (( failures > 0 )); then
    printf '%d harness checks failed\n' "$failures" >&2
    exit 1
fi
printf 'all harness checks passed\n'
