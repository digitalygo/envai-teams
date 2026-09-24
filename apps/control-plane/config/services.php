<?php

return [

    /*
    |--------------------------------------------------------------------------
    | Third Party Services
    |--------------------------------------------------------------------------
    |
    | This file is for storing the credentials for third party services such
    | as Mailgun, Postmark, AWS and more. This file provides the de facto
    | location for this type of information, allowing packages to have
    | a conventional file to locate the various service credentials.
    |
    */

    'postmark' => [
        'key' => env('POSTMARK_API_KEY'),
    ],

    'resend' => [
        'key' => env('RESEND_API_KEY'),
    ],

    'ses' => [
        'key' => env('AWS_ACCESS_KEY_ID'),
        'secret' => env('AWS_SECRET_ACCESS_KEY'),
        'region' => env('AWS_DEFAULT_REGION', 'us-east-1'),
    ],

    'slack' => [
        'notifications' => [
            'bot_user_oauth_token' => env('SLACK_BOT_USER_OAUTH_TOKEN'),
            'channel' => env('SLACK_BOT_USER_DEFAULT_CHANNEL'),
        ],
    ],

    'execution_kek' => env('EXECUTION_SIGNING_KEK'),

    'replicate' => [
        'api_token' => env('REPLICATE_API_TOKEN'),
        'base_url' => env('REPLICATE_BASE_URL', 'https://api.replicate.com/v1'),
        'webhook_secret' => env('REPLICATE_WEBHOOK_SECRET'),
    ],

    'vertex' => [
        'api_key' => env('VERTEX_AI_API_KEY'),
    ],

    'openai' => [
        'api_key' => env('OPENAI_API_KEY'),
        'base_url' => env('OPENAI_BASE_URL', 'https://api.openai.com'),
    ],

    'fal' => [
        'api_key' => env('FAL_API_KEY'),
        'base_url' => env('FAL_BASE_URL', 'https://queue.fal.run'),
        'webhook' => [
            'expected_user_id' => env('FAL_WEBHOOK_USER_ID'),
            'jwks_cache_ttl' => (int) env('FAL_WEBHOOK_JWKS_CACHE_TTL', 86400),
            'timestamp_tolerance' => (int) env('FAL_WEBHOOK_TIMESTAMP_TOLERANCE', 300),
            'verification_timeout' => (int) env('FAL_WEBHOOK_VERIFICATION_TIMEOUT', 10),
        ],
    ],

    'black_forest_labs' => [
        'api_key' => env('BLACK_FOREST_LABS_API_KEY'),
        'base_url' => env('BLACK_FOREST_LABS_BASE_URL', 'https://api.bfl.ai'),
        'webhook_secret' => env('BLACK_FOREST_LABS_WEBHOOK_SECRET'),
    ],

    'recraft' => [
        'api_key' => env('RECRAFT_API_KEY'),
        'base_url' => env('RECRAFT_BASE_URL', 'https://external.api.recraft.ai'),
    ],

    'byteplus' => [
        'api_key' => env('BYTEPLUS_API_KEY'),
        'base_url' => env('BYTEPLUS_BASE_URL', 'https://ark.ap-southeast.bytepluses.com/api/v3'),
    ],

    'openrouter' => [
        'api_key' => env('OPENROUTER_API_KEY'),
        'base_url' => env('OPENROUTER_BASE_URL', 'https://openrouter.ai/api/v1'),
    ],

];
