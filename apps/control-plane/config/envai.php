<?php

declare(strict_types=1);

return [
    'default_team_alias' => 'envai-team-default',
    'default_team' => [
        'display_name' => 'Envai default team',
    ],
    'api_keys' => [
        'token_prefix' => 'envai_sk_',
        'deny_list' => [
            'connection' => 'denylist',
            'key' => env('DENY_LIST_KEY', 'envai-auth:denied-jti'),
        ],
    ],
];
