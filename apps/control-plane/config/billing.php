<?php

declare(strict_types=1);

return [
    'enabled' => (bool) env('BILLING_ENABLED', false),

    'currency' => 'EUR',

    'scale' => 12,

    'topup' => [
        'fee_basis_points' => 550,
        'fee_policy_version' => '2026-10-30',
        'minor_unit_scale' => 2,
    ],

    'auto_recharge' => [
        'minimum_amount' => '10',
        'minimum_threshold' => '5',
        'default_amount' => '10',
        'default_threshold' => '5',
    ],

    'estimation' => [
        'cache_version' => 1,
        'cache_ttl_hours' => 6,
        'fallback_hold' => (string) env('BILLING_LLM_FALLBACK_HOLD_EUR', '1.000000000000'),
        'default_max_completion_tokens' => 4096,
    ],

    'stripe' => [
        'secret' => env('STRIPE_SECRET'),
        'webhook_secret' => env('STRIPE_WEBHOOK_SECRET'),
        'api_version' => '2026-09-30.endive',
        'livemode' => env('BILLING_STRIPE_LIVEMODE', false) === true,
        'webhook_tolerance_seconds' => 300,
    ],

    'internal_channel' => [
        'secret' => env('ENVAI_BILLING_SERVICE_SECRET'),
        'audience' => 'envai-billing',
        'timestamp_skew_seconds' => 60,
        'nonce_ttl_seconds' => 120,
        'body_limit_bytes' => 131072,
    ],
];
