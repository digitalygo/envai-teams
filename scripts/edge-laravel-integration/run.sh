#!/usr/bin/env bash
set -euo pipefail
umask 077

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "${here}/../.." && pwd)"

read -r -a compose_cmd <<< "${COMPOSE:-docker compose}"
case "${compose_cmd[0]##*/}" in
    docker|podman) ;;
    *) echo "COMPOSE must use Docker or Podman Compose" >&2; exit 1 ;;
esac
if [[ "${compose_cmd[0]##*/}" == podman && "$(podman info --format '{{.Host.NetworkBackend}}' 2>/dev/null || true)" == netavark ]] && ! command -v aardvark-dns >/dev/null 2>&1; then
    echo "Podman network DNS is unavailable (aardvark-dns missing)" >&2
    exit 1
fi

run_dir="$(mktemp -d "${TMPDIR:-/tmp}/envai-edge-laravel.XXXXXXXX")"
chmod 700 "$run_dir"
project="e$(openssl rand -hex 6)"
export RUN_DIR="$run_dir" \
    APP_KEY="base64:$(openssl rand -base64 32 | tr -d '\n')" \
    DB_PASSWORD="$(openssl rand -hex 16)" \
    WWWUSER="$(id -u)" WWWGROUP="$(id -g)" \
    EDGE_IMAGE="envai-edge-laravel-${project}:local"

c() { "${compose_cmd[@]}" -p "$project" -f "$here/compose.yaml" "$@"; }

cleanup() {
    local rc=$?
    c down -v --remove-orphans >/dev/null 2>&1 || true
    "${compose_cmd[0]}" image rm -f "$EDGE_IMAGE" >/dev/null 2>&1 || true
    rm -rf -- "$run_dir"
    exit "$rc"
}
trap cleanup EXIT INT TERM

mkdir "$run_dir/app"
tar --exclude='./.env*' --exclude='./bootstrap/cache/config.php' -cf - -C "$root/apps/control-plane" . | tar -xf - -C "$run_dir/app"

wait_for() {
    local desc="$1"; shift
    for _ in $(seq 1 90); do
        "$@" >/dev/null 2>&1 && return 0
        sleep 1
    done
    echo "FAIL: $desc" >&2
    exit 1
}

if ! "${compose_cmd[0]}" image inspect sail-8.5/app >/dev/null 2>&1; then
    c build control-plane
fi
c up -d pgsql control-plane
wait_for "disposable postgres did not become ready" c exec -T pgsql pg_isready -U sail -d testing
echo "ok: disposable postgres is ready"

if [[ ! -f "$run_dir/app/vendor/autoload.php" ]]; then
    c exec -T control-plane composer install --no-interaction --prefer-dist
fi

c exec -T control-plane test ! -e /var/www/html/bootstrap/cache/config.php \
    || { echo "FAIL: cached Laravel config must not be present" >&2; exit 1; }

c exec -T control-plane php -r '
require "vendor/autoload.php";
$app = require "bootstrap/app.php";
$app->make(Illuminate\Contracts\Console\Kernel::class)->bootstrap();
try {
    if (config("app.env") !== "testing" || ((string) (env("DB_URL") ?? "")) !== "") {
        fwrite(STDERR, "FAIL: runtime is not the disposable testing database\n");
        exit(1);
    }
    $row = Illuminate\Support\Facades\DB::connection("pgsql")->getPdo()
        ->query("SELECT current_database() AS db, current_user AS usr, inet_server_addr() AS addr, inet_server_port() AS port")
        ->fetch(PDO::FETCH_ASSOC);
    if ($row === false || $row["db"] !== "testing" || $row["usr"] !== "sail"
        || $row["addr"] !== gethostbyname("pgsql") || (int) $row["port"] !== 5432) {
        fwrite(STDERR, "FAIL: resolved database does not match the ephemeral pgsql service\n");
        exit(1);
    }
    echo "ok: preflight resolved database matches the ephemeral pgsql service\n";
} catch (Throwable $e) {
    fwrite(STDERR, "FAIL: preflight failed (".get_class($e).")\n");
    exit(1);
}
'

c exec -T control-plane php artisan migrate --force --no-interaction
wait_for "control plane did not become ready" c exec -T control-plane curl -fsS http://127.0.0.1/up
echo "ok: control plane is ready"

export REQUESTER_IP="$(c exec -T control-plane hostname -i | grep -oE '([0-9]{1,3}\.){3}[0-9]{1,3}' | head -n 1)"
[[ -n "$REQUESTER_IP" ]] || { echo "FAIL: requester IP could not be determined" >&2; exit 1; }

c build edge
c up -d edge
wait_for "edge did not become ready" c exec -T control-plane curl -fsS http://edge:80/healthz
echo "ok: edge is ready"

c cp "$here/helper.php" control-plane:/tmp/edge-laravel-helper.php
c exec -T control-plane chmod 700 /tmp/edge-laravel-helper.php
c exec -T control-plane php /tmp/edge-laravel-helper.php

echo "ok: edge-laravel integration passed"
