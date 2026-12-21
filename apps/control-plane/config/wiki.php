<?php

declare(strict_types=1);

use Illuminate\Support\Env;

$serviceToken = env('WIKI_SERVICE_TOKEN');
$ffsToken = env('WIKI_FFS_SERVICE_TOKEN');
$ffsUrl = env('WIKI_FFS_API_URL') ?: env('FAKESYSTEM_API_URL');
$dependenciesConfigured = trim((string) $serviceToken) !== ''
    && trim((string) $ffsToken) !== ''
    && trim((string) $ffsUrl) !== '';

$enabled = trim((string) Env::getRepository()->get('WIKI_ENABLED'));

return [
    'enabled' => $enabled === '' ? $dependenciesConfigured : $enabled === 'true',
    'original_sources_enabled' => Env::getRepository()->get('WIKI_ORIGINAL_SOURCES_ENABLED') === 'true',
    'source_disk' => env('WIKI_SOURCE_DISK', 's3'),
    'max_upload_bytes' => 1_000_000_000,
    'waiting_capacity' => (int) env('WIKI_WAITING_CAPACITY', 20),
    'outbox_batch_size' => (int) env('WIKI_OUTBOX_BATCH_SIZE', 10),
    'summary_model' => (string) env('WIKI_SUMMARY_MODEL', 'scaledown/summarize'),
    'summary_prompt_version' => (string) env('WIKI_SUMMARY_PROMPT_VERSION', 'wiki-summary-v2'),
    'technical_attempts' => (int) env('WIKI_TECHNICAL_ATTEMPTS', 3),
    'lease_seconds' => (int) env('WIKI_LEASE_SECONDS', 90),
    'service_token' => $serviceToken,
    'public_listing' => [
        'page_size' => (int) env('WIKI_PUBLIC_LISTING_PAGE_SIZE', 500),
        'max_entries' => (int) env('WIKI_PUBLIC_LISTING_MAX_ENTRIES', 10000),
        'max_pages' => (int) env('WIKI_PUBLIC_LISTING_MAX_PAGES', 50),
        'max_bytes' => (int) env('WIKI_PUBLIC_LISTING_MAX_BYTES', 8 * 1024 * 1024),
        'max_document_bytes' => (int) env('WIKI_PUBLIC_DOCUMENT_MAX_BYTES', 64 * 1024 * 1024),
        'max_seconds' => (float) env('WIKI_PUBLIC_LISTING_MAX_SECONDS', 10.0),
    ],
    'public_download' => [
        'max_document_bytes' => 1_000_000_000,
    ],
    'ffs' => [
        'base_url' => $ffsUrl,
        'namespace' => 'envai',
        'service_token' => $ffsToken,
        'timeout' => (int) env('WIKI_FFS_TIMEOUT', 20),
        'lease_seconds' => 30,
    ],
    'webhooks' => [
        'connect_timeout' => 5,
        'timeout' => 15,
        'max_response_bytes' => 65_536,
        'attempt_offsets' => [0, 60, 300, 900, 3600, 14400, 43200, 82800],
        'delivery_window_seconds' => 86400,
    ],
];
