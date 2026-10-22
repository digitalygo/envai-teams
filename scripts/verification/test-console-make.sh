#!/usr/bin/env bash
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
temp=$(mktemp -d "${TMPDIR:-/tmp}/envai-console-make-test.XXXXXX")
trap 'rm -rf -- "$temp"' EXIT

assert_contains() {
    local description=$1 output=$2 expected=$3
    if [[ $output == *"$expected"* ]]; then
        printf 'ok: %s\n' "$description"
    else
        printf 'FAIL: %s\n' "$description" >&2
        printf '%s\n' "$output" >&2
        exit 1
    fi
}

assert_not_contains() {
    local description=$1 output=$2 unexpected=$3
    if [[ $output != *"$unexpected"* ]]; then
        printf 'ok: %s\n' "$description"
    else
        printf 'FAIL: %s\n' "$description" >&2
        printf '%s\n' "$output" >&2
        exit 1
    fi
}

assert_ordered() {
    local description=$1 output=$2 first=$3 second=$4 third=$5
    local first_line second_line third_line
    first_line=$(awk -v needle="$first" 'index($0, needle) { print NR; exit }' <<<"$output")
    second_line=$(awk -v needle="$second" 'index($0, needle) { print NR; exit }' <<<"$output")
    third_line=$(awk -v needle="$third" 'index($0, needle) { print NR; exit }' <<<"$output")

    if [[ -n $first_line && -n $second_line && -n $third_line ]] && (( first_line < second_line && second_line < third_line )); then
        printf 'ok: %s\n' "$description"
    else
        printf 'FAIL: %s\n' "$description" >&2
        printf '%s\n' "$output" >&2
        exit 1
    fi
}

uid=$(id -u)
default_output=$(env -u CONSOLE_WORKSPACE -u CONSOLE_NODE_MODULES -u WWWUSER -u WWWGROUP make --no-print-directory -C "$root" -n console-prepare)
assert_contains 'workspace default is nonempty and suffixed with WWWUSER UID' "$default_output" "$root/apps/console/.container-work-$uid"
assert_contains 'node_modules default is nonempty' "$default_output" "$root/apps/console/node_modules"
assert_not_contains 'default paths are not empty strings' "$default_output" '""'
assert_contains 'Bun cache default is a sibling of the default workspace' "$default_output" "$root/apps/console/.container-work-$uid-bun-cache"

environment_output=$(env -u WWWUSER -u WWWGROUP CONSOLE_WORKSPACE="$temp/environment-workspace" CONSOLE_NODE_MODULES="$temp/environment-node-modules" make --no-print-directory -C "$root" -n console-prepare)
assert_contains 'environment workspace override is preserved' "$environment_output" "$temp/environment-workspace"
assert_contains 'environment node_modules override is preserved' "$environment_output" "$temp/environment-node-modules"
assert_contains 'environment Bun cache follows the workspace override' "$environment_output" "$temp/environment-workspace-bun-cache"

command_line_output=$(make --no-print-directory -C "$root" -n CONSOLE_WORKSPACE="$temp/command-line-workspace" CONSOLE_NODE_MODULES="$temp/command-line-node-modules" console-prepare)
assert_contains 'command-line workspace override is preserved' "$command_line_output" "$temp/command-line-workspace"
assert_contains 'command-line node_modules override is preserved' "$command_line_output" "$temp/command-line-node-modules"
assert_contains 'command-line Bun cache follows the workspace override' "$command_line_output" "$temp/command-line-workspace-bun-cache"

if [[ $uid == 0 ]]; then
    printf 'FAIL: console tooling must use a non-root host uid\n' >&2
    exit 1
fi

prepared_workspace="$temp/prepared-workspace"
prepared_node_modules="$temp/prepared-node-modules"
prepared_cache="$prepared_workspace-bun-cache"
make --no-print-directory -C "$root" CONSOLE_WORKSPACE="$prepared_workspace" CONSOLE_NODE_MODULES="$prepared_node_modules" console-prepare >/dev/null
for directory in "$prepared_workspace" "$prepared_node_modules" "$prepared_cache"; do
    if [[ ! -d $directory || ! -w $directory ]]; then
        printf 'FAIL: console prepare did not create a writable directory: %s\n' "$directory" >&2
        exit 1
    fi

    directory_uid=$(stat -c '%u' "$directory")
    if [[ $directory_uid != "$uid" ]]; then
        printf 'FAIL: console prepare created %s as uid %s instead of host uid %s\n' "$directory" "$directory_uid" "$uid" >&2
        exit 1
    fi
done

if [[ $prepared_cache == "$prepared_workspace/"* || $prepared_cache == "$prepared_node_modules/"* ]]; then
    printf 'FAIL: Bun cache is nested in the workspace or installed dependencies\n' >&2
    exit 1
fi
printf 'ok: console prepare creates separate writable host-owned workspace, dependency and Bun cache directories\n'

compose_output=$(make --no-print-directory -C "$root" -n 'COMPOSE=private compose' console-install)
assert_contains 'COMPOSE command-line override remains in use' "$compose_output" 'private compose --profile console-dev run --build --rm --no-deps console-tooling'
dc_output=$(make --no-print-directory -C "$root" -n 'DC=private exec' php)
assert_contains 'DC command-line override remains in use' "$dc_output" 'private exec control-plane php'

fresh_edge_output=$(env -u CONSOLE_WORKSPACE -u CONSOLE_NODE_MODULES make --no-print-directory -n -C "$root" test-edge)
assert_ordered 'fresh test-edge installs console dependencies before build and edge checks' "$fresh_edge_output" 'bun install --frozen-lockfile' 'bun run build' './infra/edge/edge-integration-test.sh'
if ordering_failure=$(assert_ordered 'out-of-order targets are rejected' "$fresh_edge_output" 'bun run build' 'bun install --frozen-lockfile' './infra/edge/edge-integration-test.sh' 2>&1); then
    printf '%s\n' 'FAIL: ordering assertion accepted a build before installation' >&2
    exit 1
fi
assert_contains 'ordering assertion rejects a build before installation' "$ordering_failure" 'FAIL: out-of-order targets are rejected'

combined_output=$(make --no-print-directory -n -C "$root" 'COMPOSE=private compose' 'DC=private exec' test)
assert_contains 'combined tests preserve Go coverage' "$combined_output" 'private compose run --rm gateway-dev go test ./...'
assert_contains 'combined tests preserve PHP coverage and DC override' "$combined_output" 'private exec control-plane php artisan test --compact'
assert_contains 'combined tests preserve debug UI coverage' "$combined_output" 'node --test debug-ui/*.test.mjs'
assert_contains 'combined tests preserve scenario consumer coverage' "$combined_output" 'node --test --experimental-test-coverage scripts/scenario-testing/example*.test.mjs'
assert_contains 'combined tests install console dependencies for a clean checkout' "$combined_output" 'private compose --profile console-dev run --build --rm --no-deps console-tooling bun install --frozen-lockfile'
assert_contains 'combined tests run console coverage' "$combined_output" 'private compose --profile console-dev run --build --rm --no-deps console-tooling bun run testcoverage'
assert_not_contains 'combined tests do not run database migrations' "$combined_output" 'artisan migrate'

node_modules_bind_count=$(grep -F -c '"${CONSOLE_NODE_MODULES:-./apps/console/node_modules}:/workspace/node_modules"' "$root/compose.yaml" || true)
if [[ $node_modules_bind_count == 2 ]]; then
    printf 'ok: both console tooling services honor the CONSOLE_NODE_MODULES override\n'
else
    printf 'FAIL: expected two CONSOLE_NODE_MODULES bind mounts, found %s\n' "$node_modules_bind_count" >&2
    exit 1
fi

dockerfile_cache_setting_count=$(grep -F -c 'BUN_INSTALL_CACHE_DIR=/bun-cache' "$root/Dockerfile.console" || true)
if [[ $dockerfile_cache_setting_count == 1 ]]; then
    printf 'ok: Dockerfile keeps Bun install cache at /bun-cache\n'
else
    printf 'FAIL: expected one Dockerfile Bun cache setting, found %s\n' "$dockerfile_cache_setting_count" >&2
    exit 1
fi

dockerfile_cache_settings=$(grep -F 'BUN_INSTALL_CACHE_DIR=' "$root/Dockerfile.console" || true)
assert_not_contains 'Dockerfile cache is outside the workspace and dependencies' "$dockerfile_cache_settings" '/workspace'

compose_cache_setting_count=$(grep -F -c 'BUN_INSTALL_CACHE_DIR: /bun-cache' "$root/compose.yaml" || true)
if [[ $compose_cache_setting_count == 2 ]]; then
    printf 'ok: both console tooling services keep Bun install cache at /bun-cache\n'
else
    printf 'FAIL: expected two Compose Bun cache settings, found %s\n' "$compose_cache_setting_count" >&2
    exit 1
fi

compose_cache_settings=$(grep -F 'BUN_INSTALL_CACHE_DIR:' "$root/compose.yaml" || true)
assert_not_contains 'Compose cache is outside the workspace and dependencies' "$compose_cache_settings" '/workspace'

cache_bind_count=$(grep -F -c '"${CONSOLE_WORKSPACE:-./apps/console/.container-work}-bun-cache:/bun-cache"' "$root/compose.yaml" || true)
if [[ $cache_bind_count == 2 ]]; then
    printf 'ok: both console tooling services bind the same separate host Bun cache\n'
else
    printf 'FAIL: expected two separate host Bun cache binds, found %s\n' "$cache_bind_count" >&2
    exit 1
fi

tooling_service=$(awk '/^    console-tooling:$/ { capture = 1 } /^    console-e2e:$/ { capture = 0 } capture { print }' "$root/compose.yaml")
e2e_service=$(awk '/^    console-e2e:$/ { capture = 1 } /^    # --- edge/ { capture = 0 } capture { print }' "$root/compose.yaml")

assert_contains 'console tooling retains its protected 512MB /tmp tmpfs' "$tooling_service" '/tmp:rw,noexec,nosuid,size=512m'
assert_contains 'console tooling retains its 4GB memory limit' "$tooling_service" 'memory: 4G'
assert_contains 'console tooling remains read-only' "$tooling_service" 'read_only: true'
assert_contains 'console tooling drops all capabilities' "$tooling_service" $'cap_drop:\n            - ALL'
assert_contains 'E2E remains network isolated' "$e2e_service" 'network_mode: none'
assert_contains 'E2E retains its protected /tmp tmpfs' "$e2e_service" '/tmp:rw,noexec,nosuid,size=1g'
assert_contains 'E2E retains its 4GB memory limit' "$e2e_service" 'memory: 4G'
assert_contains 'E2E remains read-only' "$e2e_service" 'read_only: true'
assert_contains 'E2E drops all capabilities' "$e2e_service" $'cap_drop:\n            - ALL'
