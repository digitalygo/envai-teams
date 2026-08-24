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
    ],

    'images' => [
        'upload_quota_bytes' => 200 * 1024 * 1024,
    ],
];
