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
        'pandoc_binary' => env('FAKESYSTEM_PANDOC_BINARY', '/usr/bin/pandoc'),
        'pdf_engine' => env('FAKESYSTEM_PDF_ENGINE', '/usr/bin/weasyprint'),
        'limits' => [
            'max_content_bytes' => (int) env('FAKESYSTEM_MAX_CONTENT_BYTES', 1048576),
            'max_lines' => (int) env('FAKESYSTEM_MAX_LINES', 1000),
            'max_memory_chars' => (int) env('FAKESYSTEM_MAX_MEMORY_CHARS', 12000),
            'max_entries' => (int) env('FAKESYSTEM_MAX_ENTRIES', 500),
            'pdf_timeout_seconds' => (int) env('FAKESYSTEM_PDF_TIMEOUT_SECONDS', 20),
            'pdf_max_output_bytes' => (int) env('FAKESYSTEM_PDF_MAX_OUTPUT_BYTES', 10 * 1024 * 1024),
        ],
    ],

    'images' => [
        'upload_quota_bytes' => 200 * 1024 * 1024,
    ],
];
