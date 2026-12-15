#!/bin/sh
set -e

case "${CONTAINER_ROLE:-app}" in
    app)
        curl -fsS --max-time 5 http://127.0.0.1:80/up -o /dev/null
        ;;
    queue-worker|protected-ocr-worker)
        pgrep -f "artisan queue:work" > /dev/null
        ;;
    scheduler)
        pgrep -f "artisan schedule:work" > /dev/null
        ;;
    migrate)
        ;;
    *)
        exit 1
        ;;
esac
