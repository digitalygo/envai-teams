#!/usr/bin/env bash
set -euo pipefail

command_name="${1:-}"
if [ -z "$command_name" ]; then
  printf 'Usage: %s <start|verify|cleanup> [--require-network]\n' "$0" >&2
  exit 2
fi
shift

: "${CI_CONTAINER_NAME:?CI_CONTAINER_NAME is required}"

case "$command_name" in
  start)
    require_network=0
    while [ "$#" -gt 0 ]; do
      case "$1" in
        --require-network)
          require_network=1
          shift
          ;;
        *)
          printf 'Unknown option for start: %s\n' "$1" >&2
          exit 2
          ;;
      esac
    done

    : "${RUNNER_TEMP:?RUNNER_TEMP is required}"
    : "${GITHUB_WORKSPACE:?GITHUB_WORKSPACE is required}"

    network_args=()
    env_args=()
    if [ "$require_network" -eq 1 ]; then
      : "${CI_SERVICE_NETWORK:?CI_SERVICE_NETWORK is required}"
      network_args=(--network "$CI_SERVICE_NETWORK")
      env_args=(
        -e DB_CONNECTION
        -e DB_HOST
        -e DB_PORT
        -e DB_DATABASE
        -e DB_USERNAME
        -e DB_PASSWORD
        -e REDIS_HOST
        -e REDIS_PORT
      )
    fi

    mkdir -p "$RUNNER_TEMP/control-plane-composer"
    iid_file="$RUNNER_TEMP/$CI_CONTAINER_NAME.iid"
    cid_file="$RUNNER_TEMP/$CI_CONTAINER_NAME.cid"
    work_dir_file="$RUNNER_TEMP/$CI_CONTAINER_NAME.workdir"
    docker build \
      --iidfile "$iid_file" \
      -f "$GITHUB_WORKSPACE/.github/ci/control-plane.Dockerfile" \
      "$GITHUB_WORKSPACE/.github/ci"

    work_copy="$(mktemp -d "$RUNNER_TEMP/$CI_CONTAINER_NAME-work.XXXXXX")"
    chmod 700 "$work_copy"
    printf '%s\n' "$work_copy" > "$work_dir_file"
    git -c "safe.directory=$GITHUB_WORKSPACE" -C "$GITHUB_WORKSPACE" ls-files -z \
      | tar -C "$GITHUB_WORKSPACE" --null --no-recursion -T - -cf - \
      | tar -C "$work_copy" -xpf -

    docker run --detach --rm --cidfile "$cid_file" --name "$CI_CONTAINER_NAME" \
      "${network_args[@]}" \
      --user "$(id -u):$(id -g)" \
      --cap-drop=ALL \
      --security-opt=no-new-privileges \
      --mount "type=bind,source=$work_copy,target=/work" \
      --mount "type=bind,source=$RUNNER_TEMP/control-plane-composer,target=/composer-cache" \
      --workdir /work/apps/control-plane \
      -e HOME=/tmp \
      -e COMPOSER_CACHE_DIR=/composer-cache \
      -e APP_KEY \
      -e APP_ENV \
      -e CI \
      -e GITHUB_ACTIONS \
      "${env_args[@]}" \
      "$(<"$iid_file")" sleep infinity
    ;;

  verify)
    if [ "$#" -ne 0 ]; then
      printf 'Unexpected arguments for verify\n' >&2
      exit 2
    fi
    docker exec -i "$CI_CONTAINER_NAME" bash -e -o pipefail -s <<'PHP_GUARD'
command -v php
command -v composer
if ! composer --no-ansi --version | grep -Eq '^Composer version 2\.10\.3( |$)'; then
  printf 'CI requires Composer 2.10.3\n' >&2
  exit 1
fi
php -r 'fwrite(STDOUT, "PHP_VERSION=" . PHP_VERSION . " MEMORY_LIMIT=" . ini_get("memory_limit") . PHP_EOL); exit(PHP_VERSION === "8.5.13" && ini_get("memory_limit") === "1G" ? 0 : 1);'
if ! php_modules="$(php -m)"; then
  printf 'Failed to list PHP extensions\n' >&2
  exit 1
fi
for extension in gd pdo_pgsql pgsql sqlite3 pdo_sqlite mbstring xml xmlreader dom zip bcmath sodium intl pcntl redis; do
  if ! grep -Fxq "$extension" <<< "$php_modules"; then
    printf 'Missing required PHP extension: %s\n' "$extension" >&2
    exit 1
  fi
done
PHP_GUARD
    ;;

  cleanup)
    if [ "$#" -ne 0 ]; then
      printf 'Unexpected arguments for cleanup\n' >&2
      exit 2
    fi
    : "${RUNNER_TEMP:?RUNNER_TEMP is required}"
    cid_file="$RUNNER_TEMP/$CI_CONTAINER_NAME.cid"
    work_dir_file="$RUNNER_TEMP/$CI_CONTAINER_NAME.workdir"
    cleanup_work_copy() {
      if [ -f "$work_dir_file" ]; then
        local work_copy
        work_copy="$(tr -d '\r\n' < "$work_dir_file")"
        if [ -n "$work_copy" ] && [ -d "$work_copy" ]; then
          rm -rf "$work_copy"
        fi
        rm -f "$work_dir_file"
      fi
    }
    if [ ! -f "$cid_file" ]; then
      cleanup_work_copy
      exit 0
    fi
    container_id="$(tr -d '[:space:]' < "$cid_file")"
    if [ -z "$container_id" ]; then
      rm -f "$cid_file"
      cleanup_work_copy
      exit 0
    fi
    if rm_output="$(docker rm -f "$container_id" 2>&1)"; then
      rm -f "$cid_file"
      cleanup_work_copy
      exit 0
    fi
    if docker inspect "$container_id" >/dev/null 2>&1; then
      printf '%s\n' "$rm_output" >&2
      printf 'Failed to remove owned container %s\n' "$container_id" >&2
      exit 1
    fi
    rm -f "$cid_file"
    cleanup_work_copy
    ;;

  *)
    printf 'Unknown command: %s\n' "$command_name" >&2
    exit 2
    ;;
esac
