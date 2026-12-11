#!/usr/bin/env bash
set -euo pipefail
set -o pipefail

umask 077

db_password=""
service_secret=""
database_url=""
evidence=""
php_port=""
box=""
php_service="control-plane"
go_service="execution-plane"
pgsql_service="pgsql"
cleanup_failed=0
harness=""
container_runtime=""
expected_project=""

die() {
    printf '%s\n' "$*" >&2
    exit 1
}

ipv4_private() {
    local a b c d
    IFS=. read -r a b c d <<< "$1"
    [[ $a =~ ^[0-9]+$ && $b =~ ^[0-9]+$ && $c =~ ^[0-9]+$ && $d =~ ^[0-9]+$ ]] || return 1
    (( a <= 255 && b <= 255 && c <= 255 && d <= 255 )) || return 1
    (( a == 10 || (a == 172 && b >= 16 && b <= 31) || (a == 192 && b == 168) ))
}

sanitize_stream() {
    local text
    text=$(cat)
    if [[ -n $db_password ]]; then text=${text//$db_password/[redacted]}; fi
    if [[ -n $service_secret ]]; then text=${text//$service_secret/[redacted]}; fi
    if [[ -n $database_url ]]; then text=${text//$database_url/[redacted]}; fi
    printf '%s\n' "$text"
}

stop_process() {
    local pidfile=$1 marker=$2 pid command
    pid=$(_c exec -T "$php_service" cat "$pidfile" 2>/dev/null | tr -d '\r\n') || return 0
    [[ $pid =~ ^[0-9]+$ ]] || return 0
    command=$(_c exec -T "$php_service" sh -c 'tr "\0" " " < "/proc/$1/cmdline"' _ "$pid" 2>/dev/null) || return 0
    [[ $command == *"$marker"* ]] || return 0
    _c exec -T "$php_service" kill -TERM "$pid" >/dev/null 2>&1 || true
    for _ in $(seq 1 20); do
        _c exec -T "$php_service" kill -0 "$pid" >/dev/null 2>&1 || return 0
        sleep 0.1
    done
    _c exec -T "$php_service" kill -KILL "$pid" >/dev/null 2>&1 || true
}

cleanup() {
    local status=$?
    set +e
    trap - EXIT
    if [[ -n $box ]]; then
        _c exec -T "$php_service" cat "$box/server.log" 2>/dev/null | sanitize_stream > "$evidence/server.log" || true
        stop_process "$box/server.pid" "php -S 0.0.0.0:$php_port"
        if ! _c exec -T "$php_service" rm -rf -- "$box" >/dev/null 2>&1; then
            printf 'run artifacts could not be removed: %s\n' "$box" >&2
            cleanup_failed=1
        elif ! _c exec -T "$php_service" test ! -e "$box" >/dev/null 2>&1; then
            printf 'run artifacts still exist after removal: %s\n' "$box" >&2
            cleanup_failed=1
        fi
    fi
    if (( cleanup_failed )) && (( status == 0 )); then
        status=1
    fi
    exit "$status"
}

container_label() {
    local container_id=$1 label=$2 value
    value=$("$container_runtime" inspect --format "{{index .Config.Labels \"$label\"}}" "$container_id" 2>/dev/null) || return 1
    if [[ -z $value || $value == '<no value>' ]]; then
        value=$("$container_runtime" inspect --format "{{index .Config.Labels \"io.podman.compose.${label#com.docker.compose.}\"}}" "$container_id" 2>/dev/null) || return 1
    fi
    [[ $value != '<no value>' ]] || value=""
    printf '%s\n' "$value"
}

network_label() {
    local network=$1 label=$2 value
    value=$("$container_runtime" network inspect --format "{{index .Labels \"$label\"}}" "$network" 2>/dev/null) || return 1
    if [[ -z $value || $value == '<no value>' ]]; then
        value=$("$container_runtime" network inspect --format "{{index .Labels \"io.podman.compose.${label#com.docker.compose.}\"}}" "$network" 2>/dev/null) || return 1
    fi
    [[ $value != '<no value>' ]] || value=""
    printf '%s\n' "$value"
}

assert_private_service() {
    local service=$1 container_id project service_label running networks network_count published_ports evidence_mount
    local -a ids=() network_names=()
    mapfile -t ids < <(_c ps -q "$service")
    [[ ${#ids[@]} == 1 && -n ${ids[0]} ]] || die "The private harness must own exactly one $service container."
    container_id=${ids[0]}
    project=$(container_label "$container_id" com.docker.compose.project) || die "Unable to verify the $service container owner."
    service_label=$(container_label "$container_id" com.docker.compose.service) || die "Unable to verify the $service container role."
    running=$("$container_runtime" inspect --format '{{.State.Running}}' "$container_id" 2>/dev/null) || die "Unable to verify the $service container state."
    [[ $project == "$expected_project" && $service_label == "$service" && $running == true ]] \
        || die "The $service container is not owned by the private harness project."
    networks=$("$container_runtime" inspect --format '{{range $name, $network := .NetworkSettings.Networks}}{{printf "%s\n" $name}}{{end}}' "$container_id" 2>/dev/null) \
        || die "Unable to verify the $service container network."
    mapfile -t network_names <<< "$networks"
    network_count=${#network_names[@]}
    [[ $network_count == 1 && -n ${network_names[0]} ]] || die "The $service container must use only the private harness network."
    published_ports=$("$container_runtime" inspect --format '{{range $port, $bindings := .HostConfig.PortBindings}}{{range $bindings}}{{printf "%s\n" $port}}{{end}}{{end}}' "$container_id" 2>/dev/null) \
        || die "Unable to verify the $service published ports."
    [[ -z $published_ports ]] || die "The $service container must not publish host ports."
    if [[ $service == "$php_service" || $service == "$go_service" ]]; then
        evidence_mount=$("$container_runtime" inspect --format '{{range .Mounts}}{{if eq .Destination "/evidence"}}{{printf "%s|%t\n" .Source .RW}}{{end}}{{end}}' "$container_id" 2>/dev/null) \
            || die "Unable to verify the $service evidence mount."
        [[ $evidence_mount == "$harness/evidence|true" ]] || die "The $service evidence mount must use the private harness directory."
    fi
    printf '%s\n' "${network_names[0]}"
}

validate_private_harness() {
    local requested_harness=$1 harness_owner harness_mode evidence_owner
    [[ ! -L $requested_harness && -d $requested_harness ]] || die "The private harness directory must be a real directory."
    harness=$(cd -- "$requested_harness" && pwd -P)
    [[ $harness == "$requested_harness" && $harness == "$HOME/.cache"/envai-env101-* ]] \
        || die "The private harness must be a canonical directory under ~/.cache/envai-env101-*."
    [[ ${harness##*/} =~ ^envai-env101-[0-9]{8}$ ]] || die "The private harness directory name is invalid."
    harness_owner=$(stat -c '%u' -- "$harness") || die "Unable to verify private harness ownership."
    harness_mode=$(stat -c '%a' -- "$harness") || die "Unable to verify private harness permissions."
    (( harness_owner == $(id -u) && (8#$harness_mode & 077) == 0 )) \
        || die "The private harness directory must be owned by the caller and private."
    [[ -d $harness/evidence && ! -L $harness/evidence ]] || die "The private harness evidence directory is missing or unsafe."
    [[ $(cd -- "$harness/evidence" && pwd -P) == "$harness/evidence" ]] || die "The private harness evidence directory must not use symlinks."
    evidence_owner=$(stat -c '%u' -- "$harness/evidence") || die "Unable to verify evidence directory ownership."
    [[ $evidence_owner == "$(id -u)" ]] || die "The private harness evidence directory must be owned by the caller."
}

pick_port() {
    local port attempt
    for attempt in $(seq 1 50); do
        port=$(shuf -i 20000-29999 -n 1)
        if ! _c exec -T "$php_service" bash -c "exec 3<>/dev/tcp/127.0.0.1/$port" 2>/dev/null; then
            printf '%s\n' "$port"
            return 0
        fi
    done
    return 1
}

main() {
    [[ "${ENV101_BILLING_CROSSPLANE:-}" == 1 ]] || die "Explicit ENV101_BILLING_CROSSPLANE=1 is required."
    [[ -n "${ENV101_BILLING_HARNESS_DIR:-}" ]] || die "ENV101_BILLING_HARNESS_DIR is required."
    validate_private_harness "$ENV101_BILLING_HARNESS_DIR"
    expected_project=${harness##*/}
    [[ -n "${ENV101_BILLING_COMPOSE:-}" ]] || die "ENV101_BILLING_COMPOSE is required."
    read -r -a compose_argv <<< "$ENV101_BILLING_COMPOSE"
    [[ ${#compose_argv[@]} -gt 1 && ${compose_argv[1]} == compose ]] || die "ENV101_BILLING_COMPOSE must name Docker or Podman Compose directly."
    container_runtime=${compose_argv[0]}
    case "${container_runtime##*/}" in
        docker|podman) ;;
        *) die "ENV101_BILLING_COMPOSE must use Docker or Podman Compose directly." ;;
    esac
    for argument in "${compose_argv[@]}"; do
        [[ $argument != --env-file && $argument != --env-file=* ]] \
            || die "Compose env files are disabled for the private billing harness."
    done
    _c() { (cd -- "$harness" && COMPOSE_DISABLE_ENV_FILE=1 "${compose_argv[@]}" --env-file /dev/null "$@"); }

    local services=(pgsql control-plane execution-plane)
    for service in "${services[@]}"; do
        _c ps --status running --services 2>/dev/null | grep -qx "$service" \
            || die "The private harness service $service is not running; this command never starts it."
    done

    local network_name service_network
    for service in "${services[@]}"; do
        service_network=$(assert_private_service "$service")
        if [[ -z ${network_name:-} ]]; then
            network_name=$service_network
        elif [[ $service_network != "$network_name" ]]; then
            die "All private harness services must share one isolated network."
        fi
    done
    [[ $("$container_runtime" network inspect --format '{{.Internal}}' "$network_name" 2>/dev/null) == true ]] \
        || die "The private harness network must be internal and isolated."
    [[ $(network_label "$network_name" com.docker.compose.project) == "$expected_project" ]] \
        || die "The isolated network is not owned by the private harness project."

    [[ $(_c exec -T "$php_service" printenv APP_ENV 2>/dev/null || true) == testing ]] \
        || die "The control-plane service must run with APP_ENV=testing."
    _c exec -T "$php_service" test ! -e /var/www/html/bootstrap/cache/config.php >/dev/null 2>&1 \
        || die "Remove the cached Laravel configuration before running the cross-plane check."
    for name in DB_URL DATABASE_URL; do
        if _c exec -T "$php_service" printenv "$name" >/dev/null 2>&1; then
            [[ -z "$(_c exec -T "$php_service" printenv "$name")" ]] || die "$name must not override the disposable database target."
        fi
    done

    export ENV101_BILLING_CROSSPLANE=1
    export APP_ENV=testing
    export DB_CONNECTION=pgsql
    export DB_HOST=pgsql
    export DB_PORT=5432
    export DB_DATABASE=testing
    export BILLING_ENABLED=true
    export BILLING_PAYMENTS_ENABLED=false
    export CACHE_STORE=database

    local db_user
    db_user=$(_c exec -T "$php_service" printenv DB_USERNAME 2>/dev/null || true)
    db_password=$(_c exec -T "$php_service" printenv DB_PASSWORD 2>/dev/null || true)
    [[ -n $db_user ]] || die "The control-plane database user is missing."
    [[ -n $db_password ]] || die "The control-plane database password is missing."
    export DB_USERNAME="$db_user"
    export DB_PASSWORD="$db_password"

    local db_identity
    db_identity=$(_c exec -T "$pgsql_service" psql -U "$db_user" -d "$DB_DATABASE" -v ON_ERROR_STOP=1 -Atc "SELECT current_database() || '|' || current_user" 2>/dev/null) \
        || die "The disposable PostgreSQL database connection failed."
    [[ $db_identity == "$DB_DATABASE|$db_user" ]] || die "PostgreSQL did not resolve the exact disposable database target."

    local resolved_database
    resolved_database=$(_c exec -T -e DB_DATABASE="$DB_DATABASE" "$php_service" php -r 'require "vendor/autoload.php"; $app = require "bootstrap/app.php"; $app->make(Illuminate\Contracts\Console\Kernel::class)->bootstrap(); echo config("database.connections.pgsql.database");') \
        || die "Laravel could not resolve the disposable database."
    [[ $resolved_database == "$DB_DATABASE" ]] || die "Laravel did not resolve the exact disposable database target."

    local control_plane_ip pgsql_ip
    control_plane_ip=$(_c exec -T "$go_service" getent hosts "$php_service" | awk 'NR == 1 { print $1 }') \
        || die "The control-plane internal service name is not resolvable from the Go service."
    ipv4_private "$control_plane_ip" || die "The control-plane internal service must resolve to a private address."
    pgsql_ip=$(_c exec -T "$go_service" getent hosts "$pgsql_service" | awk 'NR == 1 { print $1 }') \
        || die "The pgsql internal service name is not resolvable from the Go service."
    ipv4_private "$pgsql_ip" || die "The pgsql internal service must resolve to a private address."

    local run_id
    run_id=$(date -u +%Y%m%d%H%M%S)_$(openssl rand -hex 4)
    evidence="$harness/evidence/env101-billing-crossplane-$run_id"
    mkdir -m 700 -- "$evidence" || die "Unable to create the private per-run evidence directory."
    export ENV101_BILLING_FIXTURE_STATE="/evidence/env101-billing-crossplane-$run_id/state.json"
    export ENV101_BILLING_COVERPROFILE="/evidence/env101-billing-crossplane-$run_id/app.coverprofile"
    export CACHE_PREFIX="env101_billing_${run_id}_"

    service_secret=$(openssl rand -hex 32)
    export ENVAI_BILLING_SERVICE_SECRET="$service_secret"
    database_url="postgres://${db_user}@${DB_HOST}:${DB_PORT}/${DB_DATABASE}?sslmode=disable"
    export TEST_DATABASE_URL="$database_url"
    export PGPASSWORD="$db_password"

    trap cleanup EXIT

    local seed_env=(
        -e APP_ENV -e DB_CONNECTION -e DB_HOST -e DB_PORT -e DB_DATABASE -e DB_USERNAME -e DB_PASSWORD
        -e CACHE_STORE -e CACHE_PREFIX -e BILLING_ENABLED -e BILLING_PAYMENTS_ENABLED
        -e ENVAI_BILLING_SERVICE_SECRET -e ENV101_BILLING_CROSSPLANE
        -e ENV101_BILLING_FIXTURE_STATE -e ENV101_BILLING_COVERPROFILE
    )

    _c exec -T "${seed_env[@]}" "$php_service" php artisan db:seed --class='Database\Seeders\BillingCrossPlaneEnv101Seeder' --force --no-interaction 2>&1 | sanitize_stream > "$evidence/seeder.log" \
        || die "The Laravel cross-plane fixture seeder failed."
    _c exec -T "$php_service" sh -c 'test -s "$1" && test -f "$1" && test ! -L "$1" && test "$(stat -c %a "$1")" = 600' _ "$ENV101_BILLING_FIXTURE_STATE" >/dev/null 2>&1 \
        || die "The Laravel cross-plane fixture state is missing or unsafe."

    php_port=$(pick_port) || die "Unable to find a free loopback port inside the control-plane service."
    export ENV101_BILLING_CONTROL_PLANE_URL="http://${php_service}:${php_port}"

    box="/tmp/env101-billing-crossplane-$run_id"
    _c exec -T "$php_service" test ! -e "$box" >/dev/null 2>&1 || die "The run directory already exists."
    _c exec -T "$php_service" mkdir -p -- "$box" || die "Unable to create the control-plane run directory."
    _c exec -T "$php_service" chmod 700 -- "$box"

    _c exec -d "${seed_env[@]}" "$php_service" \
        sh -c 'echo $$ > "$1"; exec php -S 0.0.0.0:"$2" -t public public/index.php >> "$3" 2>&1' \
        _ "$box/server.pid" "$php_port" "$box/server.log"

    local ready=0
    for _ in $(seq 1 120); do
        if _c exec -T "$php_service" sh -c 'curl --silent --fail http://127.0.0.1:"$1"/up >/dev/null' _ "$php_port" 2>/dev/null; then
            ready=1
            break
        fi
        sleep 0.5
    done
    if (( ready == 0 )); then
        _c exec -T "$php_service" cat "$box/server.log" 2>/dev/null | sanitize_stream > "$evidence/server.log" || true
        die "The internal Laravel HTTP kernel did not become healthy."
    fi

    local test_env=(
        -e ENV101_BILLING_CROSSPLANE -e ENV101_BILLING_CONTROL_PLANE_URL -e ENVAI_BILLING_SERVICE_SECRET
        -e TEST_DATABASE_URL -e PGPASSWORD -e ENV101_BILLING_FIXTURE_STATE
        -e ENV101_BILLING_COVERPROFILE
    )

    local test_status=0
    _c exec -T "${test_env[@]}" "$go_service" \
        sh -c 'cd /src/apps/execution-plane && GOPROXY=off GOTOOLCHAIN=local GOFLAGS=-mod=readonly go test -race -count=1 -run "^(TestEnv101BillingCrossPlane|TestEnv101CrossPlaneGuards)$" -v -timeout 300s -covermode=atomic -coverprofile="$ENV101_BILLING_COVERPROFILE" ./internal/billing' \
        2>&1 | sanitize_stream | tee "$evidence/run.log" || test_status=${PIPESTATUS[0]}

    if grep -q 'SKIP' "$evidence/run.log"; then
        printf 'the required cross-plane invocation was skipped\n' >&2
        test_status=1
    fi

    printf 'evidence: %s\n' "$evidence"
    exit "$test_status"
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
    main "$@"
fi
