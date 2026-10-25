#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
CONTEXT_DIR="${REPO_ROOT}/infra/edge"
SUFFIX="${EDGE_TEST_SUFFIX:-$$-$(date +%s)}"
IMAGE="envai-edge-test:${SUFFIX}"
MOCK_IMAGE="envai-edge-test-mock:${SUFFIX}"
NET="envai-edge-test-${SUFFIX}"
EDGE_DEFAULT="envai-edge-test-default-${SUFFIX}"
EDGE_SWARM="envai-edge-test-swarm-${SUFFIX}"
CONTROL_MOCK="envai-edge-test-control-${SUFFIX}"
EXECUTION_MOCK="envai-edge-test-execution-${SUFFIX}"
WORKDIR="$(mktemp -d)"

cleanup() {
    local status=$?
    docker rm -f "${EDGE_DEFAULT}" "${EDGE_SWARM}" "${CONTROL_MOCK}" "${EXECUTION_MOCK}" >/dev/null 2>&1 || true
    docker network rm "${NET}" >/dev/null 2>&1 || true
    docker image rm -f "${MOCK_IMAGE}" "${IMAGE}" >/dev/null 2>&1 || true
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

edge_status() {
    local port="$1" method="$2" path="$3"
    curl -s -o /dev/null -w '%{http_code}' --max-time 15 -X "${method}" "http://127.0.0.1:${port}${path}" || true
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
    docker logs "${name}" >&2 2>&1 || true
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
require_contains "${healthcheck}" '${EDGE_ADDRESS:-:80}' "healthcheck honors EDGE_ADDRESS"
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

log "first-party caddy build provenance"
expected_go="$(gomod_entry "${CONTEXT_DIR}/go.mod" go go)" || fail "cannot derive expected go toolchain from infra/edge/go.mod"
expected_caddy="$(gomod_entry "${CONTEXT_DIR}/go.mod" github.com/caddyserver/caddy/v2)" || fail "cannot derive expected caddy version from infra/edge/go.mod"
require_ge "${expected_go#go}" "1.26.10" "declared go toolchain is not older than 1.26.10"
require_ge "${expected_caddy}" "v2.11.4" "declared caddy module is not older than v2.11.4"
build_info="$(docker run --rm --entrypoint caddy "${IMAGE}" build-info)"
require_eq "$(printf '%s\n' "${build_info}" | awk '$1=="go"{print $2}')" "${expected_go}" "caddy build-info go toolchain matches infra/edge/go.mod (${expected_go})"
module_version() { printf '%s\n' "${build_info}" | awk -v m="$1" '$1=="dep" && $2==m {print $3; exit}'; }
require_eq "$(module_version github.com/caddyserver/caddy/v2)" "${expected_caddy}" "caddy module version matches infra/edge/go.mod (${expected_caddy})"
require_ge "$(module_version golang.org/x/crypto)" "v0.55.0" "x/crypto is not older than v0.55.0"
require_ge "$(module_version golang.org/x/net)" "v0.60.0" "x/net is not older than v0.60.0"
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
while IFS= read -r line; do
	[ -z "$(printf '%s' "$line" | tr -d '\r')" ] && break
done
request_line="$(printf '%s' "${request_line}" | tr -d '\r')"
body="control ${request_line}"
printf 'HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: %s\r\nConnection: close\r\n\r\n%s' "${#body}" "$body"
MOCK
cat > "${WORKDIR}/mock/execution-handler.sh" <<'MOCK'
#!/bin/sh
read -r request_line || true
while IFS= read -r line; do
	[ -z "$(printf '%s' "$line" | tr -d '\r')" ] && break
done
printf 'HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\n'
request_line="$(printf '%s' "${request_line}" | tr -d '\r')"
first="execution ${request_line}"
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
    --tmpfs /data:rw,noexec,nosuid,size=8m,mode=0700,uid=65534,gid=65534 \
    --tmpfs /config:rw,noexec,nosuid,size=8m,mode=0700,uid=65534,gid=65534 \
    --publish 127.0.0.1::80 \
    "${IMAGE}" >/dev/null
DEFAULT_PORT="$(docker port "${EDGE_DEFAULT}" 80/tcp | head -n 1 | awk -F: '{print $NF}')"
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
wait_for_upstream "${DEFAULT_PORT}" "/api/v1/models" "control"
wait_for_upstream "${DEFAULT_PORT}" "/api/v1/chats" "execution"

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
assert_status "${DEFAULT_PORT}" "/v1" "404" "GET"
assert_status "${DEFAULT_PORT}" "/v1/anything" "404" "GET"
assert_status "${DEFAULT_PORT}" "/v1" "404" "POST"
assert_status "${DEFAULT_PORT}" "/v1/chats" "404" "POST"
assert_status "${DEFAULT_PORT}" "/internal" "404" "GET"
assert_status "${DEFAULT_PORT}" "/internal/v1/crons/tool" "404" "POST"
assert_status "${DEFAULT_PORT}" "/internal/v1/crons/occurrences/occ_test/resolve" "404" "POST"
assert_status "${DEFAULT_PORT}" "/internal/v1/crons/occurrences/occ_test/admit" "404" "POST"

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
    --tmpfs /data:rw,noexec,nosuid,size=8m,mode=0700,uid=65534,gid=65534 \
    --tmpfs /config:rw,noexec,nosuid,size=8m,mode=0700,uid=65534,gid=65534 \
    --publish 127.0.0.1::8080 \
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

log "query redaction and upstream forwarding"
QUERY_SUFFIX="$(date +%s)-$$"
SIG_VALUE="signature_sentinel_${QUERY_SUFFIX}"
TOKEN_VALUE="callback_token_sentinel_${QUERY_SUFFIX}"
HARMLESS_VALUE="harmless_${QUERY_SUFFIX}"
SUCCESS_QUERY="signature=${SIG_VALUE}&callback_token=${TOKEN_VALUE}&keep=${HARMLESS_VALUE}"
control_body="$(edge_body "${DEFAULT_PORT}" "GET" "/api/v1/models?${SUCCESS_QUERY}")"
require_contains "${control_body}" "${SUCCESS_QUERY}" "control mock received original query"
execution_body="$(edge_body "${DEFAULT_PORT}" "GET" "/api/v1/chats?${SUCCESS_QUERY}")"
require_contains "${execution_body}" "${SUCCESS_QUERY}" "execution mock received original query"

FAIL_SIG_VALUE="signature_failure_${QUERY_SUFFIX}"
FAIL_TOKEN_VALUE="callback_token_failure_${QUERY_SUFFIX}"
FAIL_HARMLESS_VALUE="harmless_failure_${QUERY_SUFFIX}"
FAIL_QUERY="signature=${FAIL_SIG_VALUE}&callback_token=${FAIL_TOKEN_VALUE}&keep=${FAIL_HARMLESS_VALUE}"
docker stop "${CONTROL_MOCK}" >/dev/null
require_eq "$(edge_status "${DEFAULT_PORT}" "GET" "/api/v1/models?${FAIL_QUERY}")" "502" "upstream failure returns 502"

sleep 1
access_logs="$(docker logs "${EDGE_DEFAULT}" 2>&1)"
require_contains "${access_logs}" "${HARMLESS_VALUE}" "success access log keeps unrelated query value"
require_contains "${access_logs}" "${FAIL_HARMLESS_VALUE}" "failure access log keeps unrelated query value"
for credential in "${SIG_VALUE}" "${TOKEN_VALUE}" "${FAIL_SIG_VALUE}" "${FAIL_TOKEN_VALUE}"; do
    case "${access_logs}" in
        *"${credential}"*) fail "access log leaked credential value ${credential}" ;;
        *) pass "access log redacted ${credential}" ;;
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
require_eq "$(wait_for_healthy "${EDGE_DEFAULT}")" "healthy" "docker healthcheck reports healthy for default :80"
require_eq "$(wait_for_healthy "${EDGE_SWARM}")" "healthy" "docker healthcheck reports healthy for swarm :8080"
docker stop --time 10 "${EDGE_DEFAULT}" >/dev/null
require_eq "$(docker inspect --format '{{.State.ExitCode}}' "${EDGE_DEFAULT}")" "0" "edge exits zero on SIGTERM"

log "edge integration tests passed"
