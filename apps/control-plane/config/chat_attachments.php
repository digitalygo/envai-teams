<?php

declare(strict_types=1);

return [
    'enabled' => (bool) env('CHAT_ATTACHMENTS_ENABLED', false),
    'disk' => env('CHAT_ATTACHMENTS_DISK', 's3'),
    'max_upload_bytes' => (int) env('CHAT_ATTACHMENTS_MAX_UPLOAD_BYTES', 1000000000),
    'max_attachments' => min(10, max(1, (int) env('CHAT_ATTACHMENTS_MAX_COUNT', 10))),
    'max_context_bytes' => (int) env('CHAT_ATTACHMENTS_MAX_CONTEXT_BYTES', 196608),
    'max_derived_bytes' => (int) env('CHAT_ATTACHMENTS_MAX_DERIVED_BYTES', 67108864),
    'max_original_bytes' => (int) env('CHAT_ATTACHMENTS_MAX_ORIGINAL_BYTES', 20971520),
    'max_total_original_bytes' => (int) env('CHAT_ATTACHMENTS_MAX_TOTAL_ORIGINAL_BYTES', 25165824),
    'draft_retention_hours' => (int) env('CHAT_ATTACHMENTS_DRAFT_RETENTION_HOURS', 24),
    'retention_days' => (int) env('CHAT_ATTACHMENTS_RETENTION_DAYS', 14),
    'snapshot_claim_seconds' => 600,
    'service_token' => env('CHAT_ATTACHMENTS_SERVICE_TOKEN'),
];
