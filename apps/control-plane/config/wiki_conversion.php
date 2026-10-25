<?php

declare(strict_types=1);

return [
    'claim_seconds' => 600,
    'max_technical_attempts' => 3,
    'callback_wait_seconds' => 900,
    'spool_retention_seconds' => 86400,
    'spool_disks' => ['s3'],
    'ffmpeg' => env('WIKI_FFMPEG_BINARY', 'ffmpeg'),
    'ffprobe' => env('WIKI_FFPROBE_BINARY', 'ffprobe'),
    'pdfinfo' => env('WIKI_PDFINFO_BINARY', 'pdfinfo'),
    'qpdf' => env('WIKI_QPDF_BINARY', 'qpdf'),
    'callback_max_bytes' => (int) env('WIKI_CALLBACK_MAX_BYTES', 8388608),
    'provider_response_max_bytes' => 8388608,
    'xlsx' => [
        'max_cells_per_sheet' => 100000,
        'max_shared_strings' => 100000,
        'max_shared_string_bytes' => 16777216,
        'max_sheets' => 1000,
        'max_node_bytes' => 1048576,
    ],
    'ffs_document_max_bytes' => (int) env('WIKI_FFS_DOCUMENT_MAX_BYTES', 67108864),
    'mistral' => [
        'api_key' => env('MISTRAL_API_KEY'),
        'account_id' => env('WIKI_MISTRAL_ACCOUNT_ID'),
        'limits_verified' => (bool) env('WIKI_MISTRAL_LIMITS_VERIFIED', false),
        'max_document_bytes' => (int) env('WIKI_MISTRAL_MAX_DOCUMENT_BYTES', 50000000),
        'tariff' => null,
    ],
    'elevenlabs' => [
        'api_key' => env('ELEVENLABS_API_KEY'),
        'account_id' => env('WIKI_ELEVENLABS_ACCOUNT_ID'),
        'webhook_id' => env('WIKI_ELEVENLABS_WEBHOOK_ID'),
        'webhook_secret' => env('WIKI_ELEVENLABS_WEBHOOK_SECRET'),
        'signature_tolerance_seconds' => 1800,
        'limits_verified' => (bool) env('WIKI_ELEVENLABS_LIMITS_VERIFIED', false),
        'max_audio_bytes' => (int) env('WIKI_ELEVENLABS_MAX_AUDIO_BYTES', 1000000000),
        'max_audio_seconds' => (float) env('WIKI_ELEVENLABS_MAX_AUDIO_SECONDS', 36000),
        'enable_logging' => (bool) env('WIKI_ELEVENLABS_ENABLE_LOGGING', true),
        'tariff' => null,
    ],
];
