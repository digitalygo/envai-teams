<?php

declare(strict_types=1);

use App\Services\Billing\BillingException;
use App\Services\Billing\Internal\BillingInternalSignature;
use Carbon\CarbonImmutable;

beforeEach(function (): void {
    config()->set('billing.internal_channel.secret', str_repeat('s', 48));
    config()->set('billing.internal_channel.timestamp_skew_seconds', 60);
    config()->set('billing.internal_channel.nonce_ttl_seconds', 120);
    config()->set('cache.default', 'array');
});

it('signs the audience, timestamp, nonce, method, path and body digest', function (): void {
    $signature = app(BillingInternalSignature::class);
    $now = CarbonImmutable::parse('2026-10-30T00:00:00Z');
    $body = '{"project_id":"prj_1"}';
    $headers = $signature->headers('post', '/internal/v1/billing/admissions/check', $body, $now);

    expect($signature->canonical(
        'envai-billing',
        (string) $now->getTimestamp(),
        substr($headers[BillingInternalSignature::HEADER_NONCE], 0, 32),
        'post',
        '/internal/v1/billing/admissions/check',
        $body,
    ))->toBe(implode("\n", [
        'envai-billing',
        (string) $now->getTimestamp(),
        $headers[BillingInternalSignature::HEADER_NONCE],
        'POST',
        '/internal/v1/billing/admissions/check',
        hash('sha256', $body),
    ]));

    $signature->verify(
        'POST',
        '/internal/v1/billing/admissions/check',
        $body,
        $headers[BillingInternalSignature::HEADER_AUDIENCE],
        $headers[BillingInternalSignature::HEADER_TIMESTAMP],
        $headers[BillingInternalSignature::HEADER_NONCE],
        $headers[BillingInternalSignature::HEADER_SIGNATURE],
        $now,
    );

    expect(true)->toBeTrue();
});

it('rejects a changed body without consuming a valid nonce', function (): void {
    $signature = app(BillingInternalSignature::class);
    $now = CarbonImmutable::now('UTC');
    $headers = $signature->headers('POST', '/internal/v1/billing/reservations', '{"invocation_id":"ainv_1"}', $now);

    expect(fn () => $signature->verify(
        'POST',
        '/internal/v1/billing/reservations',
        '{"invocation_id":"ainv_2"}',
        $headers[BillingInternalSignature::HEADER_AUDIENCE],
        $headers[BillingInternalSignature::HEADER_TIMESTAMP],
        $headers[BillingInternalSignature::HEADER_NONCE],
        $headers[BillingInternalSignature::HEADER_SIGNATURE],
        $now,
    ))->toThrow(BillingException::class, 'billing internal signature invalid');

    $signature->verify(
        'POST',
        '/internal/v1/billing/reservations',
        '{"invocation_id":"ainv_1"}',
        $headers[BillingInternalSignature::HEADER_AUDIENCE],
        $headers[BillingInternalSignature::HEADER_TIMESTAMP],
        $headers[BillingInternalSignature::HEADER_NONCE],
        $headers[BillingInternalSignature::HEADER_SIGNATURE],
        $now,
    );
});

it('rejects replayed signatures and stale timestamps', function (): void {
    $signature = app(BillingInternalSignature::class);
    $now = CarbonImmutable::now('UTC');
    $body = '{}';
    $headers = $signature->headers('POST', '/internal/v1/billing/admissions/check', $body, $now);
    $verify = fn () => $signature->verify(
        'POST',
        '/internal/v1/billing/admissions/check',
        $body,
        $headers[BillingInternalSignature::HEADER_AUDIENCE],
        $headers[BillingInternalSignature::HEADER_TIMESTAMP],
        $headers[BillingInternalSignature::HEADER_NONCE],
        $headers[BillingInternalSignature::HEADER_SIGNATURE],
        $now,
    );

    $verify();

    expect($verify)->toThrow(BillingException::class, 'billing internal replay detected');

    $staleHeaders = $signature->headers('POST', '/internal/v1/billing/admissions/check', $body, $now->subMinutes(3));

    expect(fn () => $signature->verify(
        'POST',
        '/internal/v1/billing/admissions/check',
        $body,
        $staleHeaders[BillingInternalSignature::HEADER_AUDIENCE],
        $staleHeaders[BillingInternalSignature::HEADER_TIMESTAMP],
        $staleHeaders[BillingInternalSignature::HEADER_NONCE],
        $staleHeaders[BillingInternalSignature::HEADER_SIGNATURE],
        $now,
    ))->toThrow(BillingException::class, 'billing internal signature invalid');
});

it('fails closed when the dedicated secret or shared replay cache is unavailable', function (): void {
    config()->set('billing.internal_channel.secret', 'short');

    expect(fn () => app(BillingInternalSignature::class)->headers('POST', '/internal/v1/billing/reservations', '{}'))
        ->toThrow(BillingException::class, 'billing service unavailable');

    config()->set('billing.internal_channel.secret', str_repeat('s', 48));
    config()->set('cache.default', 'file');
    $signature = app(BillingInternalSignature::class);
    $now = CarbonImmutable::now('UTC');
    $headers = $signature->headers('POST', '/internal/v1/billing/reservations', '{}', $now);

    expect(fn () => $signature->verify(
        'POST',
        '/internal/v1/billing/reservations',
        '{}',
        $headers[BillingInternalSignature::HEADER_AUDIENCE],
        $headers[BillingInternalSignature::HEADER_TIMESTAMP],
        $headers[BillingInternalSignature::HEADER_NONCE],
        $headers[BillingInternalSignature::HEADER_SIGNATURE],
        $now,
    ))->toThrow(BillingException::class, 'billing replay store unavailable');
});
