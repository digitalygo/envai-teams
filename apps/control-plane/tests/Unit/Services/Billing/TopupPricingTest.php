<?php

declare(strict_types=1);

use App\Services\Billing\BillingException;
use App\Services\Billing\Money;
use App\Services\Billing\TopupPricing;

it('applies the top-up fee at 550 basis points with half-up cents', function (): void {
    $pricing = app(TopupPricing::class);

    expect($pricing->quote('100.00')->feeAmount)->toBe('5.500000000000')
        ->and($pricing->quote('100.00')->amountBeforeTax)->toBe('105.500000000000')
        ->and($pricing->quote('100.00')->creditMinor)->toBe(10000)
        ->and($pricing->quote('100.00')->feeMinor)->toBe(550)
        ->and($pricing->quote('10.00')->feeAmount)->toBe('0.550000000000')
        ->and($pricing->quote('10.00')->amountBeforeTax)->toBe('10.550000000000')
        ->and($pricing->quote('0.10')->feeAmount)->toBe('0.010000000000')
        ->and($pricing->quote('0.01')->feeAmount)->toBe('0.000000000000');
});

it('exposes the frozen quote version and no tax rate', function (): void {
    $quote = app(TopupPricing::class)->quote('100.00');

    expect($quote->quoteVersion)->toBe((string) config('billing.topup.fee_policy_version'))
        ->and($quote->taxStatus)->toBe('stripe_tax_pending')
        ->and($quote->toArray())->not->toHaveKey('fee_amount')
        ->and($quote->toArray()['credit_amount'])->toBe('100.000000000000');
});

it('rejects non positive and non cent aligned credit amounts', function (string $amount): void {
    expect(fn (): mixed => app(TopupPricing::class)->quote($amount))->toThrow(BillingException::class);
})->with(['0', '-1.00', '0.001']);

it('computes the fee for an arbitrary frozen basis point snapshot', function (): void {
    $pricing = app(TopupPricing::class);

    expect($pricing->fee(Money::fromDecimal('100.00'), 550)->toDecimalString())->toBe('5.500000000000')
        ->and($pricing->fee(Money::fromDecimal('10.00'), 550)->toDecimalString())->toBe('0.550000000000')
        ->and($pricing->fee(Money::fromDecimal('0.10'), 550)->toDecimalString())->toBe('0.010000000000');
});
