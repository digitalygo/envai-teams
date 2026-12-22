<?php

declare(strict_types=1);

$appUrl = rtrim((string) env('APP_URL'), '/');
$parsedUrl = parse_url($appUrl);
$billingReturnUrl = filter_var($appUrl, FILTER_VALIDATE_URL) !== false
    && ($parsedUrl['scheme'] ?? null) === 'https'
    && ! isset($parsedUrl['user'])
    && ! isset($parsedUrl['query'])
    && ! isset($parsedUrl['fragment'])
    ? $appUrl.'/console/settings/company/billing/?company={company}'
    : null;

return [
    'version' => '2026-10-30.1',

    'enabled' => (bool) env('BILLING_PAYMENTS_ENABLED', false),

    'stripe' => [
        'api_base' => 'https://api.stripe.com',
        'api_version' => '2026-09-30.endive',
        'timeout_seconds' => 15,
        'connect_timeout_seconds' => 5,
        'webhook_tolerance_seconds' => 300,
        'webhook_body_limit_bytes' => 1048576,
        'tax_code' => env('BILLING_STRIPE_TAX_CODE'),
    ],

    'checkout' => [
        'payment_method_types' => ['card'],
        'billing_address_collection' => 'required',
        'tax_id_collection' => true,
        'automatic_tax' => true,
        'success_url' => env('BILLING_CHECKOUT_SUCCESS_URL') ?: $billingReturnUrl,
        'cancel_url' => env('BILLING_CHECKOUT_CANCEL_URL') ?: $billingReturnUrl,
    ],

    'setup' => [
        'success_url' => env('BILLING_SETUP_SUCCESS_URL') ?: $billingReturnUrl,
        'cancel_url' => env('BILLING_SETUP_CANCEL_URL') ?: $billingReturnUrl,
    ],

    'auto_recharge' => [
        'scan_limit' => 50,
        'payment_method_types' => ['card'],
        'tax_behavior' => 'exclusive',
        'submission_lease_seconds' => 300,
        'request_three_d_secure' => null,
    ],

    'queue' => 'default',
];
