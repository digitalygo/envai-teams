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
];
