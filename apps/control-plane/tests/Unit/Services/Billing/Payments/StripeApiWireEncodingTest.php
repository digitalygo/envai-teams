<?php

declare(strict_types=1);

use App\Services\Billing\Payments\StripeApi;
use Illuminate\Support\Facades\Http;

it('writes booleans as literal strings and preserves every other form value on the stripe wire', function (): void {
    config()->set('billing.stripe.secret', 'sk_test_wire');
    config()->set('billing_payments.stripe.api_base', 'https://api.stripe.com');
    config()->set('billing_payments.stripe.api_version', '2026-09-30.endive');
    Http::fake(['api.stripe.com/*' => Http::response(['id' => 'obj_test_wire'], 200)]);

    $stripe = app(StripeApi::class);

    $stripe->createCheckoutSession([
        'mode' => 'payment',
        'automatic_tax' => ['enabled' => true],
        'tax_id_collection' => ['enabled' => false],
        'line_items' => [
            [
                'quantity' => 1,
                'price_data' => [
                    'unit_amount' => 10550,
                    'product_data' => [
                        'name' => 'Envai prepaid credit',
                        'description' => 'Prepaid credit of 100.000000000000 EUR',
                    ],
                ],
            ],
            [
                'quantity' => 0,
                'price_data' => [
                    'unit_amount' => 0,
                    'product_data' => ['name' => 'Zero credit'],
                ],
            ],
        ],
        'metadata' => [
            'zero' => 0,
            'one' => 1,
            'string_zero' => '0',
            'string_one' => '1',
            'decimal' => '100.000000000000',
            'null_value' => null,
            'empty_list' => [],
            'flags' => ['enabled' => false, 'nested' => ['confirmed' => true]],
        ],
    ], 'idempotency_key_wire');

    $stripe->createPaymentIntent([
        'amount' => 1110,
        'currency' => 'eur',
        'off_session' => false,
        'confirm' => false,
        'metadata' => ['topup_id' => 'btop_wire'],
    ], 'idempotency_key_pi_wire');

    Http::assertSent(function ($request): bool {
        if ($request->url() !== 'https://api.stripe.com/v1/checkout/sessions') {
            return false;
        }

        $body = $request->body();
        parse_str($body, $form);

        return $request->method() === 'POST'
            && $request->hasHeader('Content-Type', 'application/x-www-form-urlencoded')
            && $request->hasHeader('Stripe-Version', '2026-09-30.endive')
            && $request->hasHeader('Idempotency-Key', 'idempotency_key_wire')
            && str_contains($body, 'automatic_tax%5Benabled%5D=true')
            && str_contains($body, 'tax_id_collection%5Benabled%5D=false')
            && ($form['mode'] ?? null) === 'payment'
            && ($form['automatic_tax']['enabled'] ?? null) === 'true'
            && ($form['tax_id_collection']['enabled'] ?? null) === 'false'
            && array_keys($form['line_items'] ?? []) === [0, 1]
            && ($form['line_items'][0]['quantity'] ?? null) === '1'
            && ($form['line_items'][0]['price_data']['unit_amount'] ?? null) === '10550'
            && ($form['line_items'][1]['quantity'] ?? null) === '0'
            && ($form['line_items'][1]['price_data']['unit_amount'] ?? null) === '0'
            && ($form['metadata']['zero'] ?? null) === '0'
            && ($form['metadata']['one'] ?? null) === '1'
            && ($form['metadata']['string_zero'] ?? null) === '0'
            && ($form['metadata']['string_one'] ?? null) === '1'
            && ($form['metadata']['decimal'] ?? null) === '100.000000000000'
            && ($form['metadata']['flags']['enabled'] ?? null) === 'false'
            && ($form['metadata']['flags']['nested']['confirmed'] ?? null) === 'true'
            && ! array_key_exists('null_value', $form['metadata'] ?? [])
            && ! array_key_exists('empty_list', $form['metadata'] ?? []);
    });

    Http::assertSent(function ($request): bool {
        if ($request->url() !== 'https://api.stripe.com/v1/payment_intents') {
            return false;
        }

        $body = $request->body();
        parse_str($body, $form);

        return $request->method() === 'POST'
            && $request->hasHeader('Content-Type', 'application/x-www-form-urlencoded')
            && $request->hasHeader('Stripe-Version', '2026-09-30.endive')
            && $request->hasHeader('Idempotency-Key', 'idempotency_key_pi_wire')
            && str_contains($body, 'off_session=false')
            && str_contains($body, 'confirm=false')
            && ($form['amount'] ?? null) === '1110'
            && ($form['currency'] ?? null) === 'eur'
            && ($form['off_session'] ?? null) === 'false'
            && ($form['confirm'] ?? null) === 'false'
            && ($form['metadata']['topup_id'] ?? null) === 'btop_wire';
    });
});
