#!/bin/sh
set -e

role="${CONTAINER_ROLE:-app}"

export CONTAINER_ROLE="$role"

mkdir -p \
    storage/app/private \
    storage/app/public \
    storage/framework/cache/data \
    storage/framework/sessions \
    storage/framework/testing \
    storage/framework/views \
    storage/logs \
    bootstrap/cache

case "$role" in
    app)
        exec apache2-foreground
        ;;
    queue-worker)
        exec php artisan queue:work --timeout="${QUEUE_WORKER_TIMEOUT:-180}"
        ;;
    protected-ocr-worker)
        exec php artisan queue:work protected-ocr
        ;;
    scheduler)
        exec php artisan schedule:work
        ;;
    migrate)
        exec php artisan migrate --force --no-interaction
        ;;
    *)
        echo "unknown CONTAINER_ROLE: $role" >&2
        exit 64
        ;;
esac
