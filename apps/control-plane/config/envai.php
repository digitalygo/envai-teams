<?php

declare(strict_types=1);

return [
    'api_keys' => [
        'token_prefix' => 'envai_sk_',
        'deny_list' => [
            'connection' => 'denylist',
            'key' => env('DENY_LIST_KEY', 'envai-auth:denied-jti'),
        ],
    ],

    'fake_filesystem' => [
        'api_url' => env('FAKESYSTEM_API_URL'),
        'http_timeout' => (int) env('FAKESYSTEM_HTTP_TIMEOUT', 30),
        'limits' => [
            'max_content_bytes' => (int) env('FAKESYSTEM_MAX_CONTENT_BYTES', 1048576),
            'max_lines' => (int) env('FAKESYSTEM_MAX_LINES', 1000),
            'max_memory_chars' => (int) env('FAKESYSTEM_MAX_MEMORY_CHARS', 12000),
            'max_entries' => (int) env('FAKESYSTEM_MAX_ENTRIES', 500),
            'max_binary_bytes' => (int) env('FAKESYSTEM_MAX_BINARY_BYTES', 10485760),
        ],
    ],

    'images' => [
        'upload_quota_bytes' => 200 * 1024 * 1024,
        'upload_quota_lock_seconds' => (int) env('ENVAI_IMAGE_UPLOAD_QUOTA_LOCK_SECONDS', 60),
        'upload_disk' => env('ENVAI_IMAGE_UPLOAD_DISK', 'local'),
        'artifact_disk' => env('ENVAI_IMAGE_ARTIFACT_DISK', 'public'),
        'private_artifact_disk' => env('ENVAI_IMAGE_PRIVATE_ARTIFACT_DISK', 'local'),
    ],

    'container_role' => env('CONTAINER_ROLE'),

    'chats' => [
        'event_retention_days' => (int) env('ENVAI_CHAT_EVENT_RETENTION_DAYS', 30),
        'context_retention_days' => (int) env('ENVAI_CHAT_CONTEXT_RETENTION_DAYS', 14),
    ],
];
