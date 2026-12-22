#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
CONTEXT_DIR="${REPO_ROOT}/infra/edge"
CONSOLE_CONTEXT_DIR="${REPO_ROOT}/apps/console"
SUFFIX="${EDGE_TEST_SUFFIX:-$$-$(date +%s)}"
IMAGE="envai-edge-test:${SUFFIX}"
CONSOLE_IMAGE="envai-console-test:${SUFFIX}"
MOCK_IMAGE="envai-edge-test-mock:${SUFFIX}"
NET="envai-edge-test-${SUFFIX}"
EDGE_DEFAULT="envai-edge-test-default-${SUFFIX}"
EDGE_SWARM="envai-edge-test-swarm-${SUFFIX}"
EDGE_TRUSTED="envai-edge-test-trusted-${SUFFIX}"
EDGE_UNTRUSTED="envai-edge-test-untrusted-${SUFFIX}"
CONSOLE_CONTAINER="envai-console-test-runtime-${SUFFIX}"
CONTROL_MOCK="envai-edge-test-control-${SUFFIX}"
EXECUTION_MOCK="envai-edge-test-execution-${SUFFIX}"

podman_network_dns_available() {
    [ "$(podman info --format '{{.Host.NetworkBackend}}' 2>/dev/null || true)" != netavark ] || command -v aardvark-dns >/dev/null 2>&1
}

if [ -z "${CONTAINER_RUNTIME:-}" ]; then
    if command -v podman >/dev/null 2>&1 \
        && podman info --format '{{.Host.Security.Rootless}}' >/dev/null 2>&1 \
        && podman_network_dns_available; then
        CONTAINER_RUNTIME=podman
    elif command -v docker >/dev/null 2>&1 && docker info --format '{{.ServerVersion}}' >/dev/null 2>&1; then
        CONTAINER_RUNTIME=docker
        if command -v podman >/dev/null 2>&1 && podman info --format '{{.Host.NetworkBackend}}' 2>/dev/null | grep -qx netavark; then
            printf '%s\n' 'Podman network-alias compatibility unavailable because aardvark-dns is missing; using Docker.'
        fi
    else
        printf '%s\n' 'FAIL: no compatible Podman or Docker runtime is available' >&2
        exit 1
    fi
fi

case "$CONTAINER_RUNTIME" in
    podman|docker)
        command -v "$CONTAINER_RUNTIME" >/dev/null 2>&1 || {
            printf 'FAIL: requested container runtime %s is not installed\n' "$CONTAINER_RUNTIME" >&2
            exit 1
        }
        if [ "$CONTAINER_RUNTIME" = podman ]; then
            podman info --format '{{.Host.Security.Rootless}}' >/dev/null 2>&1 \
                && podman_network_dns_available || {
                printf '%s\n' 'FAIL: requested Podman runtime lacks network-alias support' >&2
                exit 1
            }
        else
            docker info --format '{{.ServerVersion}}' >/dev/null 2>&1 || {
                printf '%s\n' 'FAIL: requested Docker runtime is not available' >&2
                exit 1
            }
        fi
        ;;
    *)
        printf 'FAIL: unsupported CONTAINER_RUNTIME %s\n' "$CONTAINER_RUNTIME" >&2
        exit 1
        ;;
esac

docker() {
    if [ "$CONTAINER_RUNTIME" = podman ] && [ "${1:-}" = build ]; then
        shift
        podman build --format docker "$@"
    else
        command "$CONTAINER_RUNTIME" "$@"
    fi
}

WORKDIR="$(mktemp -d "${TMPDIR:-/tmp}/envai-edge-test-${SUFFIX}.XXXXXX")"

cleanup() {
    local status=$?
    docker rm -f "${EDGE_DEFAULT}" "${EDGE_SWARM}" "${EDGE_TRUSTED}" "${EDGE_UNTRUSTED}" "${CONTROL_MOCK}" "${EXECUTION_MOCK}" "${CONSOLE_CONTAINER}" >/dev/null 2>&1 || true
    docker network rm "${NET}" >/dev/null 2>&1 || true
    docker image rm -f "${MOCK_IMAGE}" "${IMAGE}" "${CONSOLE_IMAGE}" >/dev/null 2>&1 || true
    rm -rf "${WORKDIR}"
    exit "${status}"
}
trap cleanup EXIT INT TERM

log() { printf '%s\n' "$*"; }

fail() {
    printf 'FAIL: %s\n' "$*" >&2
    exit 1
}

pass() { printf 'ok: %s\n' "$*"; }

require_eq() {
    if [ "$1" = "$2" ]; then
        pass "$3"
    else
        fail "$3 (expected '$2', got '$1')"
    fi
}

require_contains() {
    case "$1" in
        *"$2"*) pass "$3" ;;
        *) fail "$3 (missing '$2')" ;;
    esac
}

require_not_contains() {
    case "$1" in
        *"$2"*) fail "$3 (unexpected '$2')" ;;
        *) pass "$3" ;;
    esac
}

require_received() {
    case "$1" in
        *"$2"*) pass "$3 reaches upstream unchanged" ;;
        *) fail "$3 did not reach upstream unchanged" ;;
    esac
}

version_ge() {
    [ "$1" = "$2" ] && return 0
    [ "$(printf '%s\n%s\n' "$1" "$2" | sort -V | tail -n 1)" = "$1" ]
}

require_ge() {
    if version_ge "$1" "$2"; then
        pass "$3"
    else
        fail "$3 (expected >= '$2', got '$1')"
    fi
}

gomod_entry() {
    local gomod="$1" key="$2" prefix="${3:-}" parsed
    [ -r "${gomod}" ] || fail "module manifest ${gomod} is not readable"
    parsed="$(awk -v key="${key}" '
        $1 == key { count += 1; value = $2 }
        $1 == "require" && $2 == key { count += 1; value = $3 }
        END {
            if (count != 1) {
                printf "module manifest must declare exactly one %s entry, found %d\n", key, count > "/dev/stderr"
                exit 1
            }
            print value
        }' "${gomod}")" || fail "module manifest ${gomod} has malformed '${key}' metadata"
    [ -n "${parsed}" ] || fail "module manifest ${gomod} declares an empty '${key}' value"
    printf '%s%s' "${prefix}" "${parsed}"
}

edge_body() {
    local port="$1" method="$2" path="$3"
    curl -s --max-time 15 -X "${method}" "http://127.0.0.1:${port}${path}" || true
}

edge_body_with_headers() {
    local port="$1"
    shift
    curl -s --max-time 15 "$@" "http://127.0.0.1:${port}/api/v1/models" || true
}

edge_status() {
    local port="$1" method="$2" path="$3"
    curl -s -o /dev/null -w '%{http_code}' --max-time 15 -X "${method}" "http://127.0.0.1:${port}${path}" || true
}

edge_header() {
    local port="$1" method="$2" path="$3" header="$4"
    curl -sD - -o /dev/null --max-time 15 -X "${method}" "http://127.0.0.1:${port}${path}" | awk -v header="${header}" 'tolower($1) == tolower(header ":") { sub(/^[^:]*:[[:space:]]*/, ""); sub(/\r$/, ""); print; exit }'
}

assert_routed() {
    local port="$1" path="$2" expected="$3" method="${4:-GET}" body
    body="$(edge_body "${port}" "${method}" "${path}")"
    case "${body}" in
        *"${expected}"*) pass "${method} ${path} routed to ${expected}" ;;
        *) fail "${method} ${path} expected ${expected}, got '${body}'" ;;
    esac
}

assert_status() {
    local port="$1" path="$2" expected="$3" method="${4:-GET}" code
    code="$(edge_status "${port}" "${method}" "${path}")"
    require_eq "${code}" "${expected}" "${method} ${path} status ${expected}"
}

wait_for_health() {
    local name="$1" port="$2" attempt
    for attempt in $(seq 1 40); do
        if curl -fsS --max-time 2 "http://127.0.0.1:${port}/healthz" >/dev/null 2>&1; then
            return 0
        fi
        sleep 0.5
    done
    fail "edge ${name} healthz never became ready"
}

assert_clean_runtime_logs() {
    local name="$1" logs sentinel
    logs="$(docker logs "${name}" 2>&1)"
    for sentinel in "unable to create folder" "read-only file system"; do
        case "${logs}" in
            *"${sentinel}"*) fail "${name} logs contain '${sentinel}'" ;;
            *) pass "${name} logs clean of '${sentinel}'" ;;
        esac
    done
    for sentinel in "/.config/caddy" "/.local/share/caddy"; do
        case "${logs}" in
            *"${sentinel}"*) fail "${name} logs reference HOME/XDG fallback path ${sentinel}" ;;
            *) pass "${name} logs clean of fallback ${sentinel}" ;;
        esac
    done
}

wait_for_upstream() {
    local port="$1" path="$2" expected="$3" attempt body
    for attempt in $(seq 1 40); do
        body="$(edge_body "${port}" "GET" "${path}")"
        case "${body}" in
            *"${expected}"*) return 0 ;;
        esac
        sleep 0.5
    done
    fail "upstream ${path} never returned ${expected}"
}

wait_for_healthy() {
    local name="$1" status="none" tries=0
    while [ "${tries}" -lt 60 ]; do
        status="$(docker inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}' "${name}")"
        if [ "${status}" = "healthy" ]; then
            break
        fi
        tries=$((tries + 1))
        sleep 1
    done
    printf '%s' "${status}"
}

log "using ${CONTAINER_RUNTIME} for isolated runtime tests"
log "build console static runtime from narrow context"
[ -f "${CONSOLE_CONTEXT_DIR}/package.json" ] || fail "console package.json is missing"
[ -f "${CONSOLE_CONTEXT_DIR}/bun.lock" ] || fail "console bun.lock is missing"
[ -f "${CONSOLE_CONTEXT_DIR}/out/index.html" ] || fail "console export is missing; use make test-edge"
docker build \
    --build-context "console-export=${CONSOLE_CONTEXT_DIR}/out" \
    --file "${REPO_ROOT}/Dockerfile.console" \
    --target console-runtime-prebuilt \
    --tag "${CONSOLE_IMAGE}" \
    "${CONSOLE_CONTEXT_DIR}"

require_eq "$(docker image inspect --format '{{.Config.User}}' "${CONSOLE_IMAGE}")" "65534:65534" "console runtime user is 65534:65534"
require_eq "$(docker run --rm --entrypoint sh "${CONSOLE_IMAGE}" -c 'test -f /srv/index.html && test -d /srv/_next/static && echo root')" "root" "console export is copied to the static web root"
require_eq "$(docker run --rm --entrypoint sh "${CONSOLE_IMAGE}" -c 'command -v node >/dev/null 2>&1 && echo present || echo absent')" "absent" "console runtime contains no Node.js"
require_eq "$(docker run --rm --entrypoint sh "${CONSOLE_IMAGE}" -c 'stat -c "%a %u:%g" /etc/caddy/Caddyfile')" "444 0:0" "console Caddyfile is root-owned and read-only"
asset_path="$(docker run --rm --entrypoint sh "${CONSOLE_IMAGE}" -c 'find /srv/_next/static -type f -print -quit' | sed 's#^/srv/##')"
[ -n "${asset_path}" ] || fail "console export contains no Next.js static asset"
docker run --rm --entrypoint caddy "${CONSOLE_IMAGE}" validate --config /etc/caddy/Caddyfile --adapter caddyfile
pass "console Caddy configuration validates"

log "build edge image from narrow context"
docker build --file "${REPO_ROOT}/Dockerfile.edge" --tag "${IMAGE}" "${CONTEXT_DIR}"

log "image metadata"
require_eq "$(docker image inspect --format '{{.Config.User}}' "${IMAGE}")" "65534:65534" "runtime user is 65534:65534"
require_eq "$(docker image inspect --format '{{.Config.StopSignal}}' "${IMAGE}")" "SIGTERM" "stop signal is SIGTERM"
cmd="$(docker image inspect --format '{{json .Config.Cmd}}' "${IMAGE}")"
require_eq "${cmd}" '["caddy","run","--config","/etc/caddy/Caddyfile","--adapter","caddyfile"]' "explicit caddy run command"
require_eq "$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.title"}}' "${IMAGE}")" "Envai AaaS edge" "title label"
require_eq "$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.source"}}' "${IMAGE}")" "https://github.com/digitalygo/envai-teams" "source label"
require_eq "$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.version"}}' "${IMAGE}")" "dev" "version label"
require_eq "$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "${IMAGE}")" "local" "revision label"
require_contains "$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.description"}}' "${IMAGE}")" "Envai AaaS edge" "description label"
healthcheck="$(docker image inspect --format '{{json .Config.Healthcheck}}' "${IMAGE}")"
require_contains "${healthcheck}" "/healthz" "healthcheck probes healthz"
require_contains "${healthcheck}" '${EDGE_ADDRESS:-:8080}' "healthcheck honors EDGE_ADDRESS"
image_env() { docker image inspect --format '{{range .Config.Env}}{{println .}}{{end}}' "${IMAGE}" | awk -v key="$1" -F= '$1==key{sub(/^[^=]*=/,""); print; exit}'; }
require_eq "$(image_env HOME)" "/tmp" "runtime HOME is /tmp"
require_eq "$(image_env XDG_CONFIG_HOME)" "/config" "runtime XDG_CONFIG_HOME is /config"
require_eq "$(image_env XDG_DATA_HOME)" "/data" "runtime XDG_DATA_HOME is /data"

log "validate caddy configuration"
docker run --rm --entrypoint caddy "${IMAGE}" validate --config /etc/caddy/Caddyfile --adapter caddyfile
docker run --rm \
    -e EDGE_ADDRESS=:8080 \
    -e CONTROL_UPSTREAM=control-plane:80 \
    -e EXECUTION_UPSTREAM=execution-plane:8081 \
    --entrypoint caddy "${IMAGE}" validate --config /etc/caddy/Caddyfile --adapter caddyfile
pass "caddy validates with default and swarm settings"
docker run --rm \
    -e EDGE_TRUSTED_PROXIES= \
    --entrypoint caddy "${IMAGE}" validate --config /etc/caddy/Caddyfile --adapter caddyfile
docker run --rm \
    -e EDGE_TRUSTED_PROXIES="10.0.0.0/8 192.168.0.0/16 203.0.113.10" \
    --entrypoint caddy "${IMAGE}" validate --config /etc/caddy/Caddyfile --adapter caddyfile
pass "caddy validates with empty and explicit trusted proxy lists"

log "first-party caddy build provenance"
expected_go="$(gomod_entry "${CONTEXT_DIR}/go.mod" go go)" || fail "cannot derive expected go toolchain from infra/edge/go.mod"
expected_caddy="$(gomod_entry "${CONTEXT_DIR}/go.mod" github.com/caddyserver/caddy/v2)" || fail "cannot derive expected caddy version from infra/edge/go.mod"
expected_go_jose="$(gomod_entry "${CONTEXT_DIR}/go.mod" github.com/go-jose/go-jose/v4)" || fail "cannot derive expected go-jose version from infra/edge/go.mod"
require_ge "${expected_go#go}" "1.26.12" "declared go toolchain is not older than 1.26.12"
require_ge "${expected_caddy}" "v2.11.4" "declared caddy module is not older than v2.11.4"
require_ge "${expected_go_jose}" "v4.1.6" "declared go-jose/v4 is not older than v4.1.6"
build_info="$(docker run --rm --entrypoint caddy "${IMAGE}" build-info)"
require_eq "$(printf '%s\n' "${build_info}" | awk '$1=="go"{print $2}')" "${expected_go}" "caddy build-info go toolchain matches infra/edge/go.mod (${expected_go})"
module_version() { printf '%s\n' "${build_info}" | awk -v m="$1" '$1=="dep" && $2==m {print $3; exit}'; }
require_eq "$(module_version github.com/caddyserver/caddy/v2)" "${expected_caddy}" "caddy module version matches infra/edge/go.mod (${expected_caddy})"
require_ge "$(module_version github.com/go-jose/go-jose/v4)" "v4.1.6" "go-jose/v4 is not older than v4.1.6"
require_ge "$(module_version golang.org/x/crypto)" "v0.55.0" "x/crypto is not older than v0.55.0"
require_ge "$(module_version golang.org/x/net)" "v0.64.0" "x/net is not older than v0.64.0"
require_ge "$(module_version golang.org/x/text)" "v0.39.0" "x/text is not older than v0.39.0"
require_ge "$(module_version google.golang.org/grpc)" "v1.83.2" "grpc is not older than v1.83.2"

log "runtime metadata and context hygiene"
require_eq "$(docker run --rm --entrypoint sh "${IMAGE}" -c 'id -u')" "65534" "container uid"
require_eq "$(docker run --rm --entrypoint sh "${IMAGE}" -c 'id -g')" "65534" "container gid"
require_eq "$(docker run --rm --entrypoint sh "${IMAGE}" -c 'stat -c "%a %u:%g" /etc/caddy/Caddyfile')" "444 0:0" "caddyfile root-owned mode 0444"
require_eq "$(docker run --rm --entrypoint sh "${IMAGE}" -c 'stat -c "%a %u:%g" /etc/caddy')" "755 0:0" "caddy config directory root-owned mode 0755"
for dir in /data /data/caddy /config /config/caddy; do
    require_eq "$(docker run --rm --entrypoint sh "${IMAGE}" -c "stat -c '%a %u:%g' ${dir}")" "700 65534:65534" "${dir} owned by 65534 mode 0700"
done
require_eq "$(docker run --rm --entrypoint sh "${IMAGE}" -c 'find / -name Caddyfile -type f 2>/dev/null | wc -l' | tr -d ' ')" "1" "exactly one caddyfile in image"
require_eq "$(docker run --rm --entrypoint sh "${IMAGE}" -c 'test -e /edge-integration-test.sh && echo yes || echo no')" "no" "test script excluded from image"
require_eq "$(docker run --rm --entrypoint sh "${IMAGE}" -c 'test -e /infra && echo yes || echo no')" "no" "source tree excluded from image"
host_hash="$(sha256sum "${CONTEXT_DIR}/Caddyfile" | awk '{print $1}')"
image_hash="$(docker run --rm --entrypoint sha256sum "${IMAGE}" /etc/caddy/Caddyfile | awk '{print $1}')"
require_eq "${image_hash}" "${host_hash}" "baked caddyfile matches canonical source"
require_eq "$(cat "${CONTEXT_DIR}/.dockerignore")" $'*\n!Caddyfile\n!main.go\n!go.mod\n!go.sum' "dockerignore allowlists caddyfile and edge go module only"
for manifest in main.go go.mod go.sum; do
    if [ -f "${CONTEXT_DIR}/${manifest}" ]; then
        pass "edge build context provides ${manifest}"
    else
        fail "edge build context missing ${manifest}"
    fi
done
require_eq "$(docker run --rm --entrypoint sh "${IMAGE}" -c 'find / \( -name main.go -o -name go.mod -o -name go.sum \) -type f 2>/dev/null | wc -l' | tr -d ' ')" "0" "no go manifest or source files in runtime image"

log "prepare disposable upstream mocks"
mkdir -p "${WORKDIR}/mock"
cat > "${WORKDIR}/mock/control-handler.sh" <<'MOCK'
#!/bin/sh
read -r request_line || true
csrf_header=""
xsrf_header=""
turn_proof_header=""
simulator_device_header=""
host_header="<absent>"
xfproto_header="<absent>"
xfport_header="<absent>"
xff_header="<absent>"
xfhost_header="<absent>"
forwarded_header="<absent>"
while IFS= read -r line; do
	line="$(printf '%s' "${line}" | tr -d '\r')"
	[ -z "${line}" ] && break
	line_lower="$(printf '%s' "${line}" | tr '[:upper:]' '[:lower:]')"
	case "${line_lower}" in
		x-csrf-token:*)
			csrf_header="${line#*:}"
			csrf_header="${csrf_header# }"
			;;
		x-xsrf-token:*)
			xsrf_header="${line#*:}"
			xsrf_header="${xsrf_header# }"
			;;
		x-envai-turn-proof:*)
			turn_proof_header="${line#*:}"
			turn_proof_header="${turn_proof_header# }"
			;;
		x-envai-simulator-device:*)
			simulator_device_header="${line#*:}"
			simulator_device_header="${simulator_device_header# }"
			;;
		host:*)
			host_header="${line#*:}"
			host_header="${host_header# }"
			;;
		x-forwarded-proto:*)
			xfproto_header="${line#*:}"
			xfproto_header="${xfproto_header# }"
			;;
		x-forwarded-port:*)
			xfport_header="${line#*:}"
			xfport_header="${xfport_header# }"
			;;
		x-forwarded-for:*)
			xff_header="${line#*:}"
			xff_header="${xff_header# }"
			;;
		x-forwarded-host:*)
			xfhost_header="${line#*:}"
			xfhost_header="${xfhost_header# }"
			;;
		forwarded:*)
			forwarded_header="${line#*:}"
			forwarded_header="${forwarded_header# }"
			;;
	esac
done
request_line="$(printf '%s' "${request_line}" | tr -d '\r')"
body="control ${request_line} x-csrf-token=${csrf_header} x-xsrf-token=${xsrf_header} x-envai-turn-proof=${turn_proof_header} x-envai-simulator-device=${simulator_device_header} host=${host_header} xfp=${xfproto_header} xfport=${xfport_header} xff=${xff_header} xfh=${xfhost_header} forwarded=${forwarded_header}"
case "${request_line}" in
	*" /api/v1/auth/csrf "*)
		printf 'HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: %s\r\nConnection: close\r\n\r\n%s' "${#body}" "$body"
		;;
	*" /api/v1/auth "*|*" /api/v1/auth/"*)
		printf 'HTTP/1.1 401 Unauthorized\r\nContent-Type: text/plain\r\nCache-Control: public, max-age=600\r\nContent-Length: %s\r\nConnection: close\r\n\r\n%s' "${#body}" "$body"
		;;
	*)
		printf 'HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: %s\r\nConnection: close\r\n\r\n%s' "${#body}" "$body"
		;;
esac
MOCK
cat > "${WORKDIR}/mock/execution-handler.sh" <<'MOCK'
#!/bin/sh
read -r request_line || true
turn_proof_header=""
simulator_device_header=""
while IFS= read -r line; do
	line="$(printf '%s' "${line}" | tr -d '\r')"
	[ -z "${line}" ] && break
	line_lower="$(printf '%s' "${line}" | tr '[:upper:]' '[:lower:]')"
	case "${line_lower}" in
		x-envai-turn-proof:*)
			turn_proof_header="${line#*:}"
			turn_proof_header="${turn_proof_header# }"
			;;
		x-envai-simulator-device:*)
			simulator_device_header="${line#*:}"
			simulator_device_header="${simulator_device_header# }"
			;;
	esac
done
printf 'HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\n'
request_line="$(printf '%s' "${request_line}" | tr -d '\r')"
first="execution ${request_line} x-envai-turn-proof=${turn_proof_header} x-envai-simulator-device=${simulator_device_header}"
printf '%x\r\n%s\r\n' "${#first}" "${first}"
case "${request_line}" in
	*capabilities*) sleep 2 ;;
esac
printf '6\r\nfinal\n\r\n'
printf '0\r\n\r\n'
MOCK
cat > "${WORKDIR}/mock/control-listener.sh" <<'MOCK'
#!/bin/sh
exec nc -lk -p 80 -e /mock/control-handler.sh
MOCK
cat > "${WORKDIR}/mock/execution-listener.sh" <<'MOCK'
#!/bin/sh
exec nc -lk -p 8081 -e /mock/execution-handler.sh
MOCK
cat > "${WORKDIR}/Dockerfile" <<EOF
FROM ${IMAGE}
USER root
COPY mock /mock
RUN chmod 0755 /mock/*.sh
EOF
docker build --tag "${MOCK_IMAGE}" "${WORKDIR}"

docker network create "${NET}" >/dev/null

log "start hardened edge before upstreams exist"
docker run -d --name "${EDGE_DEFAULT}" \
    --network "${NET}" \
    --user 65534:65534 \
    --read-only \
    --cap-drop ALL \
    --cap-add NET_BIND_SERVICE \
    --security-opt no-new-privileges \
    --tmpfs /tmp:rw,noexec,nosuid,size=8m \
    -e HOME=/tmp \
    -e XDG_CONFIG_HOME=/tmp/config \
    -e XDG_DATA_HOME=/tmp/data \
    --publish 127.0.0.1::8080 \
    "${IMAGE}" >/dev/null
DEFAULT_PORT="$(docker port "${EDGE_DEFAULT}" 8080/tcp | head -n 1 | awk -F: '{print $NF}')"
wait_for_health "${EDGE_DEFAULT}" "${DEFAULT_PORT}"
assert_clean_runtime_logs "${EDGE_DEFAULT}"
require_contains "$(docker inspect --format '{{json .HostConfig.SecurityOpt}}' "${EDGE_DEFAULT}")" "no-new-privileges" "default edge runs with no-new-privileges"
require_eq "$(edge_status "${DEFAULT_PORT}" "GET" "/healthz")" "200" "healthz 200 with upstreams down"
require_eq "$(edge_body "${DEFAULT_PORT}" "GET" "/healthz")" "OK" "healthz body while upstreams down"

log "start disposable upstream mocks"
docker run -d --name "${CONTROL_MOCK}" --network "${NET}" --network-alias control-plane \
    --entrypoint sh "${MOCK_IMAGE}" /mock/control-listener.sh >/dev/null
docker run -d --name "${EXECUTION_MOCK}" --network "${NET}" --network-alias gateway --network-alias execution-plane \
    --entrypoint sh "${MOCK_IMAGE}" /mock/execution-listener.sh >/dev/null
docker run -d --name "${CONSOLE_CONTAINER}" --network "${NET}" --network-alias console \
    --user 65534:65534 \
    --read-only \
    --cap-drop ALL \
    --security-opt no-new-privileges \
    --tmpfs /tmp:rw,noexec,nosuid,size=8m \
    --memory 256m \
    --cpus 0.5 \
    "${CONSOLE_IMAGE}" >/dev/null
wait_for_upstream "${DEFAULT_PORT}" "/api/v1/models" "control"
wait_for_upstream "${DEFAULT_PORT}" "/api/v1/chats" "execution"
wait_for_upstream "${DEFAULT_PORT}" "/console/" "<!DOCTYPE"
require_eq "$(wait_for_healthy "${CONSOLE_CONTAINER}")" "healthy" "console Docker healthcheck reports healthy"

log "routing with local defaults"
assert_routed "${DEFAULT_PORT}" "/api/v1/chats" "execution"
assert_routed "${DEFAULT_PORT}" "/api/v1/chats/abc/messages" "execution"
assert_routed "${DEFAULT_PORT}" "/api/v1/chats/abc/events" "execution"
assert_routed "${DEFAULT_PORT}" "/api/v1/capabilities" "execution"
assert_routed "${DEFAULT_PORT}" "/api/v1/atp/v3/capabilities" "execution"
assert_routed "${DEFAULT_PORT}" "/api/v1/atp/v3/chats/abc/events" "execution"
assert_routed "${DEFAULT_PORT}" "/api/v1/atp/v3/chats/abc/messages" "execution"
assert_routed "${DEFAULT_PORT}" "/api/v1/workspaces/1/chats" "control"
assert_routed "${DEFAULT_PORT}" "/api/v1/api-keys" "control"
assert_routed "${DEFAULT_PORT}" "/api/v1/images" "control"
assert_routed "${DEFAULT_PORT}" "/api/v1/models" "control"
assert_routed "${DEFAULT_PORT}" "/.well-known/jwks.json" "control"
assert_routed "${DEFAULT_PORT}" "/up" "control"

log "console static paths, assets, and response headers"
assert_status "${DEFAULT_PORT}" "/" "302" "GET"
require_eq "$(edge_header "${DEFAULT_PORT}" "GET" "/" "Location")" "/console/" "service root redirects to the console"
assert_status "${DEFAULT_PORT}" "/" "302" "HEAD"
require_eq "$(edge_header "${DEFAULT_PORT}" "HEAD" "/" "Location")" "/console/" "HEAD advertises the same console location"
console_landing="$(curl --fail --silent --show-error --location --max-redirs 1 --max-time 15 "http://127.0.0.1:${DEFAULT_PORT}/")" || fail "cannot reach the console from the service root"
require_contains "${console_landing}" '/console/brand/favicon.ico' "following the service root serves the actual console HTML"
assert_status "${DEFAULT_PORT}" "/console" "308" "GET"
require_eq "$(edge_header "${DEFAULT_PORT}" "GET" "/console" "Location")" "/console/" "console root redirects to the base path with trailing slash"
assert_status "${DEFAULT_PORT}" "/console/" "200" "GET"
require_contains "$(edge_body "${DEFAULT_PORT}" "GET" "/console/")" "<!DOCTYPE" "console root serves the generated HTML"
assert_status "${DEFAULT_PORT}" "/console/login" "308" "GET"
require_eq "$(edge_header "${DEFAULT_PORT}" "GET" "/console/login" "Location")" "/console/login/" "nested console pages redirect to trailing slash"
assert_status "${DEFAULT_PORT}" "/console/login/" "200" "GET"
assert_status "${DEFAULT_PORT}" "/console/dashboard" "308" "GET"
assert_status "${DEFAULT_PORT}" "/console/dashboard/" "200" "GET"
assert_status "${DEFAULT_PORT}" "/console/${asset_path}" "200" "GET"
assert_status "${DEFAULT_PORT}" "/console/brand/favicon.ico" "200" "GET"
require_contains "$(edge_body "${DEFAULT_PORT}" "GET" "/console/")" '/console/brand/favicon.ico' "console HTML links the Envai favicon"
assert_status "${DEFAULT_PORT}" "/console/brand/envai-logo.svg" "200" "GET"
require_contains "$(edge_body "${DEFAULT_PORT}" "GET" "/console/brand/envai-logo.svg")" "<svg" "console serves the Envai logo asset"
require_eq "$(edge_header "${DEFAULT_PORT}" "GET" "/console/${asset_path}" "X-Content-Type-Options")" "nosniff" "console assets carry nosniff"
assert_status "${DEFAULT_PORT}" "/console/__console_missing__/" "404" "GET"
require_eq "$(edge_header "${DEFAULT_PORT}" "GET" "/console/__console_missing__/" "X-Content-Type-Options")" "nosniff" "console 404 carries nosniff"
assert_routed "${DEFAULT_PORT}" "/consolefoo" "control"

log "auth response cache policy"
assert_status "${DEFAULT_PORT}" "/api/v1/auth" "401" "GET"
require_eq "$(edge_header "${DEFAULT_PORT}" "GET" "/api/v1/auth" "Cache-Control")" "no-store" "exact auth route forces no-store"
assert_status "${DEFAULT_PORT}" "/api/v1/auth/login" "401" "POST"
require_eq "$(edge_header "${DEFAULT_PORT}" "POST" "/api/v1/auth/login" "Cache-Control")" "no-store" "nested auth route forces no-store"
assert_status "${DEFAULT_PORT}" "/api/v1/authentic" "200" "GET"
require_eq "$(edge_header "${DEFAULT_PORT}" "GET" "/api/v1/authentic" "Cache-Control")" "" "auth prefix neighbor does not get no-store"
assert_status "${DEFAULT_PORT}" "/v1" "404" "GET"
assert_status "${DEFAULT_PORT}" "/v1/anything" "404" "GET"
assert_status "${DEFAULT_PORT}" "/v1" "404" "POST"
assert_status "${DEFAULT_PORT}" "/v1/chats" "404" "POST"
assert_status "${DEFAULT_PORT}" "/internal" "404" "GET"
assert_status "${DEFAULT_PORT}" "/internal/v1/crons/tool" "404" "POST"
assert_status "${DEFAULT_PORT}" "/internal/v1/billing/admissions/check" "404" "POST"
assert_status "${DEFAULT_PORT}" "/internal/v1/billing/reservations" "404" "POST"
assert_status "${DEFAULT_PORT}" "/internal/v1/billing/reservations/bres_test/settle" "404" "POST"
assert_status "${DEFAULT_PORT}" "/internal/v1/crons/occurrences/occ_test/resolve" "404" "POST"
assert_status "${DEFAULT_PORT}" "/internal/v1/crons/occurrences/occ_test/admit" "404" "POST"
assert_status "${DEFAULT_PORT}" "/internal/v1/crons/occurrences/occ_test/deliver" "404" "POST"

log "streaming flush"
stream_out="${WORKDIR}/stream.out"
: > "${stream_out}"
curl -sN --max-time 10 "http://127.0.0.1:${DEFAULT_PORT}/api/v1/capabilities" > "${stream_out}" &
stream_pid=$!
sleep 1
if grep -q "execution" "${stream_out}"; then
    pass "first chunk arrived before upstream completed"
else
    fail "first chunk missing one second after request"
fi
if grep -q "final" "${stream_out}"; then
    fail "upstream completed before the streaming assertion"
else
    pass "upstream still open after first chunk"
fi
wait "${stream_pid}" || true
require_contains "$(cat "${stream_out}")" "final" "stream completed with final chunk"

log "explicit swarm settings"
docker run -d --name "${EDGE_SWARM}" \
    --network "${NET}" \
    --user 65534:65534 \
    --read-only \
    --cap-drop ALL \
    --cap-add NET_BIND_SERVICE \
    --security-opt no-new-privileges \
    --tmpfs /tmp:rw,noexec,nosuid,size=8m \
    --publish 127.0.0.1::8080 \
    -e HOME=/tmp \
    -e XDG_CONFIG_HOME=/tmp/config \
    -e XDG_DATA_HOME=/tmp/data \
    -e EDGE_ADDRESS=:8080 \
    -e CONTROL_UPSTREAM=control-plane:80 \
    -e EXECUTION_UPSTREAM=execution-plane:8081 \
    "${IMAGE}" >/dev/null
SWARM_PORT="$(docker port "${EDGE_SWARM}" 8080/tcp | head -n 1 | awk -F: '{print $NF}')"
wait_for_health "${EDGE_SWARM}" "${SWARM_PORT}"
assert_clean_runtime_logs "${EDGE_SWARM}"
require_contains "$(docker inspect --format '{{json .HostConfig.SecurityOpt}}' "${EDGE_SWARM}")" "no-new-privileges" "swarm edge runs with no-new-privileges"
require_eq "$(edge_body "${SWARM_PORT}" "GET" "/healthz")" "OK" "swarm healthz on :8080"
assert_routed "${SWARM_PORT}" "/api/v1/capabilities" "execution"
assert_routed "${SWARM_PORT}" "/api/v1/atp/v3/capabilities" "execution"
assert_routed "${SWARM_PORT}" "/api/v1/atp/v3/chats/abc/events" "execution"
assert_routed "${SWARM_PORT}" "/api/v1/atp/v3/chats/abc/messages" "execution"
assert_routed "${SWARM_PORT}" "/api/v1/chats" "execution"
assert_routed "${SWARM_PORT}" "/api/v1/workspaces/1/chats" "control"
assert_status "${SWARM_PORT}" "/v1/foo" "404" "GET"
assert_status "${SWARM_PORT}" "/internal/v1/crons/tool" "404" "POST"
assert_status "${SWARM_PORT}" "/internal/v1/crons/occurrences/occ_test/resolve" "404" "POST"
assert_status "${SWARM_PORT}" "/internal/v1/crons/occurrences/occ_test/admit" "404" "POST"
assert_status "${SWARM_PORT}" "/internal/v1/crons/occurrences/occ_test/deliver" "404" "POST"

log "trusted proxy forwarded headers"
PEER_IP="$(docker logs "${EDGE_DEFAULT}" 2>&1 | grep -o '"remote_ip":"[^"]*"' | tail -n 1 | cut -d'"' -f4)"
[ -n "${PEER_IP}" ] || fail "could not discover immediate tcp peer from edge access logs"
pass "discovered immediate tcp peer ${PEER_IP}"
docker run -d --name "${EDGE_TRUSTED}" \
    --network "${NET}" \
    --user 65534:65534 \
    --read-only \
    --cap-drop ALL \
    --cap-add NET_BIND_SERVICE \
    --security-opt no-new-privileges \
    --tmpfs /tmp:rw,noexec,nosuid,size=8m \
    --publish 127.0.0.1::8080 \
    -e HOME=/tmp \
    -e XDG_CONFIG_HOME=/tmp/config \
    -e XDG_DATA_HOME=/tmp/data \
    -e "EDGE_TRUSTED_PROXIES=${PEER_IP} 203.0.113.10" \
    "${IMAGE}" >/dev/null
TRUSTED_PORT="$(docker port "${EDGE_TRUSTED}" 8080/tcp | head -n 1 | awk -F: '{print $NF}')"
wait_for_health "${EDGE_TRUSTED}" "${TRUSTED_PORT}"
assert_routed "${TRUSTED_PORT}" "/api/v1/models" "control"
trusted_body="$(edge_body_with_headers "${TRUSTED_PORT}" \
    -H "Host: example.com" \
    -H "X-Forwarded-Proto: https" \
    -H "X-Forwarded-Port: 443" \
    -H "X-Forwarded-For: 203.0.113.9" \
    -H "X-Forwarded-Host: public.example" \
    -H "Forwarded: host=public.example; proto=https")"
require_contains "${trusted_body}" "xfp=https" "trusted peer forwarded proto https reaches upstream"
require_contains "${trusted_body}" "xfport=443" "trusted peer forwarded port 443 reaches upstream"
require_contains "${trusted_body}" "xff=${PEER_IP} " "trusted peer forwarded for is synthesized from the immediate peer"
require_not_contains "${trusted_body}" "203.0.113.9" "trusted peer cannot supply forwarded for"
require_contains "${trusted_body}" "xfh=example.com " "trusted peer forwarded host is synthesized from the host header"
require_not_contains "${trusted_body}" "public.example" "trusted peer cannot supply forwarded host"
require_contains "${trusted_body}" "forwarded=<absent>" "trusted peer cannot supply forwarded header"
require_contains "${trusted_body}" "host=example.com " "trusted peer leaves the request host unchanged"
trusted_port_body="$(edge_body_with_headers "${TRUSTED_PORT}" \
    -H "Host: example.com" \
    -H "X-Forwarded-Proto: https" \
    -H "X-Forwarded-Port: 8443")"
require_contains "${trusted_port_body}" "xfport=8443" "trusted peer nonstandard forwarded port reaches upstream"

docker run -d --name "${EDGE_UNTRUSTED}" \
    --network "${NET}" \
    --user 65534:65534 \
    --read-only \
    --cap-drop ALL \
    --cap-add NET_BIND_SERVICE \
    --security-opt no-new-privileges \
    --tmpfs /tmp:rw,noexec,nosuid,size=8m \
    --publish 127.0.0.1::8080 \
    -e HOME=/tmp \
    -e XDG_CONFIG_HOME=/tmp/config \
    -e XDG_DATA_HOME=/tmp/data \
    -e "EDGE_TRUSTED_PROXIES=203.0.113.10" \
    "${IMAGE}" >/dev/null
UNTRUSTED_PORT="$(docker port "${EDGE_UNTRUSTED}" 8080/tcp | head -n 1 | awk -F: '{print $NF}')"
wait_for_health "${EDGE_UNTRUSTED}" "${UNTRUSTED_PORT}"
assert_routed "${UNTRUSTED_PORT}" "/api/v1/models" "control"
default_body="$(edge_body_with_headers "${DEFAULT_PORT}" \
    -H "Host: example.com:8443" \
    -H "X-Forwarded-Proto: https" \
    -H "X-Forwarded-Port: 443" \
    -H "X-Forwarded-For: 203.0.113.9" \
    -H "X-Forwarded-Host: public.example" \
    -H "Forwarded: host=public.example")"
require_contains "${default_body}" "xfp=http" "default closed edge ignores forwarded proto claims"
require_contains "${default_body}" "xfport=<absent>" "default closed edge drops forwarded port claims so the host port fallback applies"
require_contains "${default_body}" "xff=${PEER_IP} " "default closed edge ignores forwarded for claims"
require_contains "${default_body}" "host=example.com:8443 " "default closed edge leaves the nonstandard host port unchanged"
require_contains "${default_body}" "xfh=example.com:8443" "default closed edge synthesizes forwarded host from the host header"
require_not_contains "${default_body}" "xfh=public.example" "default closed edge ignores forwarded host claims"
require_contains "${default_body}" "forwarded=<absent>" "default closed edge drops forwarded header claims"
untrusted_body="$(edge_body_with_headers "${UNTRUSTED_PORT}" \
    -H "Host: example.com:8443" \
    -H "X-Forwarded-Proto: https" \
    -H "X-Forwarded-Port: 443" \
    -H "X-Forwarded-For: 203.0.113.9")"
require_contains "${untrusted_body}" "xfp=http" "untrusted peer forwarded proto claims are ignored"
require_contains "${untrusted_body}" "xfport=<absent>" "untrusted peer forwarded port claims are ignored"
require_contains "${untrusted_body}" "xff=${PEER_IP} " "untrusted peer forwarded for claims are ignored"
require_contains "${untrusted_body}" "host=example.com:8443 " "untrusted peer leaves the nonstandard host port unchanged"
spoof_body="$(edge_body_with_headers "${UNTRUSTED_PORT}" \
    -H "Host: example.com" \
    -H "X-Forwarded-Proto: https" \
    -H "X-Forwarded-Port: 443" \
    -H "X-Forwarded-For: 203.0.113.10" \
    -H "X-Forwarded-Host: public.example" \
    -H "Forwarded: host=public.example")"
require_contains "${spoof_body}" "xfp=http" "forwarded for spoofing the whitelisted peer grants no proto trust"
require_contains "${spoof_body}" "xfport=<absent>" "forwarded for spoofing the whitelisted peer grants no port trust"
require_contains "${spoof_body}" "xff=${PEER_IP} " "forwarded for spoofing the whitelisted peer is not appended"
require_contains "${spoof_body}" "xfh=example.com " "forwarded for spoofing the whitelisted peer synthesizes forwarded host from the host header"
require_not_contains "${spoof_body}" "public.example" "forwarded for spoofing the whitelisted peer cannot supply forwarded host"
require_contains "${spoof_body}" "forwarded=<absent>" "forwarded for spoofing the whitelisted peer cannot supply forwarded header"

log "query and credential header redaction with upstream forwarding"
QUERY_SUFFIX="$(date +%s)-$$"
SIG_VALUE="signature_sentinel_${QUERY_SUFFIX}"
TOKEN_VALUE="callback_token_sentinel_${QUERY_SUFFIX}"
HARMLESS_VALUE="harmless_${QUERY_SUFFIX}"
SUCCESS_QUERY="signature=${SIG_VALUE}&callback_token=${TOKEN_VALUE}&keep=${HARMLESS_VALUE}"
control_body="$(edge_body "${DEFAULT_PORT}" "GET" "/api/v1/models?${SUCCESS_QUERY}")"
require_contains "${control_body}" "${SUCCESS_QUERY}" "control mock received original query"
execution_body="$(edge_body "${DEFAULT_PORT}" "GET" "/api/v1/chats?${SUCCESS_QUERY}")"
require_contains "${execution_body}" "${SUCCESS_QUERY}" "execution mock received original query"

CSRF_HEADER_SENTINEL="csrf_header_sentinel_${QUERY_SUFFIX}"
XSRF_HEADER_SENTINEL="xsrf_header_sentinel_${QUERY_SUFFIX}"
AUTHORIZATION_SENTINEL="authorization_sentinel_${QUERY_SUFFIX}"
COOKIE_SENTINEL="cookie_sentinel_${QUERY_SUFFIX}"
TURN_PROOF_SENTINEL="turn_proof_sentinel_${QUERY_SUFFIX}"
SIMULATOR_DEVICE_SENTINEL="simulator_device_sentinel_${QUERY_SUFFIX}"
csrf_body_file="${WORKDIR}/csrf-response"
csrf_status="$(curl -s -o "${csrf_body_file}" -w '%{http_code}' --max-time 15 \
    -H "X-CSRF-TOKEN: ${CSRF_HEADER_SENTINEL}" \
    -H "X-XSRF-TOKEN: ${XSRF_HEADER_SENTINEL}" \
    -H "Authorization: Bearer ${AUTHORIZATION_SENTINEL}" \
    -H "Cookie: session=${COOKIE_SENTINEL}" \
    -H "X-Envai-Turn-Proof: ${TURN_PROOF_SENTINEL}" \
    -H "X-Envai-Simulator-Device: ${SIMULATOR_DEVICE_SENTINEL}" \
    "http://127.0.0.1:${DEFAULT_PORT}/api/v1/auth/csrf")"
csrf_body="$(<"${csrf_body_file}")"
require_eq "${csrf_status}" "200" "CSRF header request succeeds through auth route"
require_contains "${csrf_body}" "x-csrf-token=${CSRF_HEADER_SENTINEL}" "control upstream receives unchanged X-CSRF-TOKEN"
require_contains "${csrf_body}" "x-xsrf-token=${XSRF_HEADER_SENTINEL}" "control upstream receives unchanged X-XSRF-TOKEN"
require_received "${csrf_body}" "${TURN_PROOF_SENTINEL}" "control upstream receives unchanged X-Envai-Turn-Proof"
require_received "${csrf_body}" "${SIMULATOR_DEVICE_SENTINEL}" "control upstream receives unchanged X-Envai-Simulator-Device"
execution_credential_body_file="${WORKDIR}/execution-credential-response"
execution_credential_status="$(curl -s -o "${execution_credential_body_file}" -w '%{http_code}' --max-time 15 \
    -H "X-Envai-Turn-Proof: ${TURN_PROOF_SENTINEL}" \
    -H "X-Envai-Simulator-Device: ${SIMULATOR_DEVICE_SENTINEL}" \
    "http://127.0.0.1:${DEFAULT_PORT}/api/v1/atp/v3/chats/abc/local-operations")"
require_eq "${execution_credential_status}" "200" "credential header request succeeds through execution route"
execution_credential_body="$(<"${execution_credential_body_file}")"
require_received "${execution_credential_body}" "${TURN_PROOF_SENTINEL}" "execution upstream receives unchanged X-Envai-Turn-Proof"
require_received "${execution_credential_body}" "${SIMULATOR_DEVICE_SENTINEL}" "execution upstream receives unchanged X-Envai-Simulator-Device"

FAIL_SIG_VALUE="signature_failure_${QUERY_SUFFIX}"
FAIL_TOKEN_VALUE="callback_token_failure_${QUERY_SUFFIX}"
FAIL_HARMLESS_VALUE="harmless_failure_${QUERY_SUFFIX}"
FAIL_QUERY="signature=${FAIL_SIG_VALUE}&callback_token=${FAIL_TOKEN_VALUE}&keep=${FAIL_HARMLESS_VALUE}"
FAIL_CSRF_HEADER_SENTINEL="csrf_failure_sentinel_${QUERY_SUFFIX}"
FAIL_XSRF_HEADER_SENTINEL="xsrf_failure_sentinel_${QUERY_SUFFIX}"
FAIL_AUTHORIZATION_SENTINEL="authorization_failure_sentinel_${QUERY_SUFFIX}"
FAIL_COOKIE_SENTINEL="cookie_failure_sentinel_${QUERY_SUFFIX}"
FAIL_TURN_PROOF_SENTINEL="turn_proof_failure_sentinel_${QUERY_SUFFIX}"
FAIL_SIMULATOR_DEVICE_SENTINEL="simulator_device_failure_sentinel_${QUERY_SUFFIX}"
docker stop "${CONTROL_MOCK}" >/dev/null
require_eq "$(edge_status "${DEFAULT_PORT}" "GET" "/api/v1/models?${FAIL_QUERY}")" "502" "upstream failure returns 502"
FAIL_CSRF_STATUS="$(curl -s -o /dev/null -w '%{http_code}' --max-time 15 \
    -H "X-CSRF-TOKEN: ${FAIL_CSRF_HEADER_SENTINEL}" \
    -H "X-XSRF-TOKEN: ${FAIL_XSRF_HEADER_SENTINEL}" \
    -H "Authorization: Bearer ${FAIL_AUTHORIZATION_SENTINEL}" \
    -H "Cookie: session=${FAIL_COOKIE_SENTINEL}" \
    -H "X-Envai-Turn-Proof: ${FAIL_TURN_PROOF_SENTINEL}" \
    -H "X-Envai-Simulator-Device: ${FAIL_SIMULATOR_DEVICE_SENTINEL}" \
    "http://127.0.0.1:${DEFAULT_PORT}/api/v1/auth/csrf")"
require_eq "${FAIL_CSRF_STATUS}" "502" "CSRF header request reports upstream failure"
docker stop "${EXECUTION_MOCK}" >/dev/null
FAIL_EXECUTION_STATUS="$(curl -s -o /dev/null -w '%{http_code}' --max-time 15 \
    -H "X-Envai-Turn-Proof: ${FAIL_TURN_PROOF_SENTINEL}" \
    -H "X-Envai-Simulator-Device: ${FAIL_SIMULATOR_DEVICE_SENTINEL}" \
    "http://127.0.0.1:${DEFAULT_PORT}/api/v1/atp/v3/chats/abc/local-operations")"
require_eq "${FAIL_EXECUTION_STATUS}" "502" "credential header request reports execution upstream failure"

sleep 1
access_logs="$(docker logs "${EDGE_DEFAULT}" 2>&1)"
require_contains "${access_logs}" "${HARMLESS_VALUE}" "success access log keeps unrelated query value"
require_contains "${access_logs}" "${FAIL_HARMLESS_VALUE}" "failure access log keeps unrelated query value"
for credential in "${SIG_VALUE}" "${TOKEN_VALUE}" "${FAIL_SIG_VALUE}" "${FAIL_TOKEN_VALUE}" \
    "${CSRF_HEADER_SENTINEL}" "${XSRF_HEADER_SENTINEL}" "${FAIL_CSRF_HEADER_SENTINEL}" "${FAIL_XSRF_HEADER_SENTINEL}" \
    "${AUTHORIZATION_SENTINEL}" "${COOKIE_SENTINEL}" "${FAIL_AUTHORIZATION_SENTINEL}" "${FAIL_COOKIE_SENTINEL}"; do
    case "${access_logs}" in
        *"${credential}"*) fail "access log leaked credential value ${credential}" ;;
        *) pass "access log redacted ${credential}" ;;
    esac
done
for credential_entry in \
    "success X-Envai-Turn-Proof|${TURN_PROOF_SENTINEL}" \
    "success X-Envai-Simulator-Device|${SIMULATOR_DEVICE_SENTINEL}" \
    "failure X-Envai-Turn-Proof|${FAIL_TURN_PROOF_SENTINEL}" \
    "failure X-Envai-Simulator-Device|${FAIL_SIMULATOR_DEVICE_SENTINEL}"; do
    credential_label="${credential_entry%%|*}"
    credential_value="${credential_entry#*|}"
    case "${access_logs}" in
        *"${credential_value}"*) fail "access log leaked ${credential_label} value" ;;
        *) pass "access log redacted ${credential_label} value" ;;
    esac
done

log "runtime listeners and logging"
if docker exec "${EDGE_DEFAULT}" nc -z 127.0.0.1 2019 >/dev/null 2>&1; then
    fail "admin listener is open on 2019"
else
    pass "admin listener disabled"
fi
if docker exec "${EDGE_DEFAULT}" nc -z 127.0.0.1 443 >/dev/null 2>&1; then
    fail "https listener is open on 443"
else
    pass "https listener disabled"
fi
access_line="$(docker logs "${EDGE_DEFAULT}" 2>&1 | grep -F '"logger":"http.log.access"' | grep -F '"uri":"/healthz"' | tail -n 1)"
if [ -z "${access_line}" ]; then
    fail "no json access log line for healthz"
fi
case "${access_line}" in
    \{*) pass "json access log present" ;;
    *) fail "access log is not json: ${access_line}" ;;
esac

log "health and signal handling"
require_eq "$(wait_for_healthy "${EDGE_DEFAULT}")" "healthy" "docker healthcheck reports healthy for default :8080"
require_eq "$(wait_for_healthy "${EDGE_SWARM}")" "healthy" "docker healthcheck reports healthy for swarm :8080"
docker stop --time 10 "${EDGE_DEFAULT}" >/dev/null
require_eq "$(docker inspect --format '{{.State.ExitCode}}' "${EDGE_DEFAULT}")" "0" "edge exits zero on SIGTERM"

log "edge integration tests passed"
