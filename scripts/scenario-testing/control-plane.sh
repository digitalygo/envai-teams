#!/bin/sh
set -eu
umask 077
mkdir -p storage/app/private storage/framework/cache/data storage/framework/sessions storage/framework/views storage/logs
export APP_KEY="$(cat /scenario/app-key)"
export DB_PASSWORD="$(cat /scenario/database-password)"
export EXECUTION_SIGNING_KEK="$(cat /scenario/execution-signing-kek)"
exec "$@"
