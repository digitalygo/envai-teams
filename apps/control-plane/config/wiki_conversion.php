<?php

declare(strict_types=1);

use App\Services\Wiki\Conversion\ElevenLabsProvider;

return [
    'claim_seconds' => 600,
    'max_technical_attempts' => 3,
    'callback_wait_seconds' => 900,
    'spool_retention_seconds' => 86400,
    'spool_disks' => ['s3'],
    'ffmpeg' => env('WIKI_FFMPEG_BINARY', 'ffmpeg'),
    'ffprobe' => env('WIKI_FFPROBE_BINARY', 'ffprobe'),
    'pdfinfo' => env('WIKI_PDFINFO_BINARY', 'pdfinfo'),
    'pdftotext' => env('WIKI_PDFTOTEXT_BINARY', 'pdftotext'),
    'pdfimages' => env('WIKI_PDFIMAGES_BINARY', 'pdfimages'),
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
    'ffs_document_max_bytes' => (int) env('WIKI_FFS_DOCUMENT_MAX_BYTES', 134217728),
    'mistral' => [
        'api_key' => env('MISTRAL_API_KEY'),
        'account_id' => env('WIKI_MISTRAL_ACCOUNT_ID'),
        'max_document_bytes' => (int) env('WIKI_MISTRAL_MAX_DOCUMENT_BYTES', 50000000),
        'tariff' => [
            'id' => 'mistral-ocr-4-1-pages',
            'version' => 'ocr41-standard-2026-11-v1',
            'provider_account' => env('WIKI_MISTRAL_ACCOUNT_ID'),
            'model' => 'mistral-ocr-4-1',
            'unit' => 'pages_processed',
            'currency' => 'USD',
            'unit_price' => '0.004',
            'minimum_units' => '1',
            'rounding_step' => '1',
        ],
    ],
    'elevenlabs' => [
        'api_key' => env('ELEVENLABS_API_KEY'),
        'account_id' => env('WIKI_ELEVENLABS_ACCOUNT_ID'),
        'webhook_id' => env('WIKI_ELEVENLABS_WEBHOOK_ID'),
        'webhook_secret' => env('WIKI_ELEVENLABS_WEBHOOK_SECRET'),
        'signature_tolerance_seconds' => 1800,
        'max_audio_bytes' => (int) env('WIKI_ELEVENLABS_MAX_AUDIO_BYTES', 3_000_000_000),
        'max_audio_seconds' => (float) env('WIKI_ELEVENLABS_MAX_AUDIO_SECONDS', 36000),
        'enable_logging' => (bool) env('WIKI_ELEVENLABS_ENABLE_LOGGING', true),
        'tariff' => [
            'id' => 'elevenlabs-scribe-v3-file',
            'version' => 'scribe-v3-file-2026-12-v1',
            'provider_account' => env('WIKI_ELEVENLABS_ACCOUNT_ID'),
            'model' => ElevenLabsProvider::MODEL,
            'unit' => 'audio_duration_secs',
            'currency' => 'USD',
            'unit_price' => '0.20',
            'price_unit_denominator' => '3600',
            'minimum_units' => '0',
            'rounding_step' => '0.000000000001',
        ],
    ],
];
