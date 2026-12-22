<?php

declare(strict_types=1);

return [
    'auth' => [
        'password_reset_url' => env('ENVAI_PASSWORD_RESET_URL'),
    ],

    'invitations' => [
        'expiry_days' => (int) env('ENVAI_INVITATION_EXPIRY_DAYS', 7),
        'landing_url' => env('ENVAI_INVITATION_LANDING_URL', rtrim((string) env('APP_URL', 'http://localhost'), '/').'/console/invitations/accept'),
    ],

    'api_keys' => [
        'token_prefix' => 'envai_sk_',
        'token_use' => 'project_api_key',
        'issuer' => 'envai-teams',
        'audience' => 'envai-project-api',
        'required_scope' => 'completions:write',
        'deny_list' => [
            'connection' => 'denylist',
            'key' => env('DENY_LIST_KEY', 'envai-auth:denied-jti'),
        ],
    ],

    'fake_filesystem' => [
        'api_url' => env('FAKESYSTEM_API_URL'),
        'http_timeout' => (int) env('FAKESYSTEM_HTTP_TIMEOUT', 30),
        'limits' => [
            'max_content_bytes' => (int) env('FAKESYSTEM_MAX_CONTENT_BYTES', 10485760),
            'max_lines' => (int) env('FAKESYSTEM_MAX_LINES', 10000),
            'max_memory_chars' => (int) env('FAKESYSTEM_MAX_MEMORY_CHARS', 24000),
            'max_entries' => (int) env('FAKESYSTEM_MAX_ENTRIES', 1000),
            'max_binary_bytes' => (int) env('FAKESYSTEM_MAX_BINARY_BYTES', 10485760),
        ],
    ],

    'images' => [
        'upload_quota_bytes' => 200 * 1024 * 1024,
        'upload_quota_lock_seconds' => (int) env('ENVAI_IMAGE_UPLOAD_QUOTA_LOCK_SECONDS', 60),
    ],

    'media' => [
        'max_object_bytes' => 50 * 1024 * 1024,
        'retention_seconds' => 7200,
        'staging_seconds' => 7200,
        'encryption_enabled' => env('ENVAI_MEDIA_ENCRYPTION_ENABLED', false),
        'key_connection' => env('ENVAI_MEDIA_KEY_CONNECTION', 'media_keyring'),
        'key_prefix' => env('ENVAI_MEDIA_KEY_PREFIX', 'envai:media:key:'),
        'identifier_lookup_secret' => env('ENVAI_MEDIA_LOOKUP_SECRET'),
        'storage_prefix' => env('ENVAI_MEDIA_STORAGE_PREFIX', 'media/v1/local'),
        'journal_write_lease_seconds' => (int) env('ENVAI_MEDIA_JOURNAL_WRITE_LEASE_SECONDS', 300),
        'journal_reclaim_lease_seconds' => (int) env('ENVAI_MEDIA_JOURNAL_RECLAIM_LEASE_SECONDS', 120),
        'journal_pending_grace_seconds' => (int) env('ENVAI_MEDIA_JOURNAL_PENDING_GRACE_SECONDS', 900),
        'journal_reclaim_batch' => (int) env('ENVAI_MEDIA_JOURNAL_RECLAIM_BATCH', 50),
        'journal_reclaim_overlap_minutes' => (int) env('ENVAI_MEDIA_JOURNAL_RECLAIM_OVERLAP_MINUTES', 30),
    ],

    'reporting' => [
        'max_days' => (int) env('ENVAI_REPORTING_MAX_DAYS', 365),
        'default_days' => (int) env('ENVAI_REPORTING_DEFAULT_DAYS', 30),
        'per_page' => (int) env('ENVAI_REPORTING_PER_PAGE', 100),
        'max_per_page' => (int) env('ENVAI_REPORTING_MAX_PER_PAGE', 200),
        'max_log_per_page' => (int) env('ENVAI_REPORTING_MAX_LOG_PER_PAGE', 200),
    ],

    'cleanup' => [
        'deadline_seconds' => (int) env('ENVAI_CLEANUP_DEADLINE_SECONDS', 60),
    ],

    'chats' => [
        'event_retention_days' => (int) env('ENVAI_CHAT_EVENT_RETENTION_DAYS', 30),
        'context_retention_days' => (int) env('ENVAI_CHAT_CONTEXT_RETENTION_DAYS', 14),
    ],

    'crons' => [
        'max_duration_days' => (int) env('CHAT_CRON_MAX_DURATION_DAYS', 30),
        'gateway_url' => env('CRON_GATEWAY_URL', 'http://execution-plane:8081'),
        'service_secret' => env('ENVAI_CRON_SERVICE_SECRET'),
        'body_limit_bytes' => 131072,
        'signature_skew_seconds' => 60,
        'nonce_ttl_seconds' => 120,
        'http_timeout_seconds' => 5,
        'scan_batch_size' => 100,
        'scan_slot_batch_size' => 50,
        'dispatch_batch_size' => 200,
        'delivery_lease_seconds' => 120,
        'delivery_retry_delays' => [15, 30, 60],
        'admission_grace_seconds' => 300,
        'terminal_retention_days' => (int) env('CHAT_CRON_TERMINAL_RETENTION_DAYS', 30),
        'prompt_max_characters' => 16000,
        'prompt_max_bytes' => 65536,
    ],

    'model_catalog' => [
        'repository' => env('ENVAI_MODEL_CATALOG_REPOSITORY', 'digitalygo/envai-teams-models'),
        'ref' => env('ENVAI_MODEL_CATALOG_REF', 'main'),
        'connect_timeout_seconds' => (int) env('ENVAI_MODEL_CATALOG_CONNECT_TIMEOUT', 30),
        'timeout_seconds' => (int) env('ENVAI_MODEL_CATALOG_TIMEOUT', 30),
        'max_attempts' => (int) env('ENVAI_MODEL_CATALOG_MAX_ATTEMPTS', 3),
        'retry_delay_milliseconds' => (int) env('ENVAI_MODEL_CATALOG_RETRY_DELAY_MS', 1000),
        'max_retry_after_seconds' => (int) env('ENVAI_MODEL_CATALOG_MAX_RETRY_AFTER', 30),
        'page_size' => (int) env('ENVAI_MODEL_CATALOG_PAGE_SIZE', 500),
        'max_pages' => (int) env('ENVAI_MODEL_CATALOG_MAX_PAGES', 50),
        'shrink_threshold_percent' => (int) env('ENVAI_MODEL_CATALOG_SHRINK_PERCENT', 95),
        'lock_key' => env('ENVAI_MODEL_CATALOG_LOCK_KEY', 'envai:model-catalog:openrouter-sync'),
        'lock_seconds' => (int) env('ENVAI_MODEL_CATALOG_LOCK_SECONDS', 900),
    ],
];
