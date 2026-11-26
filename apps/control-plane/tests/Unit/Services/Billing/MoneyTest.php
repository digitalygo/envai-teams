<?php

declare(strict_types=1);

use App\Services\Billing\BillingException;
use App\Services\Billing\Money;

it('keeps provider amounts exact at twelve fractional digits', function (): void {
    expect(Money::fromDecimal('0.003')->toDecimalString())->toBe('0.003000000000')
        ->and(Money::fromDecimal('100')->toDecimalString())->toBe('100.000000000000')
        ->and(Money::fromDecimal('-0.000000000001')->toDecimalString())->toBe('-0.000000000001')
        ->and(Money::fromDecimal('0.003')->toDecimalString())->toBe(Money::fromDecimal('0.003000000000')->toDecimalString());
});

it('rejects malformed and over-precise amounts', function (string $amount): void {
    expect(fn (): Money => Money::fromDecimal($amount))->toThrow(BillingException::class);
})->with(['1e-3', '0.0000000000001', ' 1.00', '1.00 ', '01.00', '.5', '1.', 'abc']);

it('converts exact minor units and micros', function (): void {
    expect(Money::fromMinorUnits(550, 2)->toDecimalString())->toBe('5.500000000000')
        ->and(Money::fromMinorUnits(1, 2)->toDecimalString())->toBe('0.010000000000')
        ->and(Money::fromMicros('3000')->toDecimalString())->toBe('0.003000000000')
        ->and(Money::fromMicros(123456789)->toDecimalString())->toBe('123.456789000000');
});

it('requires exact minor unit representation', function (): void {
    expect(fn (): int => Money::fromDecimal('0.003')->toMinorUnits(2))->toThrow(BillingException::class)
        ->and(Money::fromDecimal('0.01')->toMinorUnits(2))->toBe(1)
        ->and(Money::fromDecimal('100.00')->toMinorUnits(2))->toBe(10000);
});

it('compares and adds without floating point drift', function (): void {
    $sum = Money::fromDecimal('0.001')->add(Money::fromDecimal('0.002'));

    expect($sum->toDecimalString())->toBe('0.003000000000')
        ->and($sum->compare(Money::fromDecimal('0.003')))->toBe(0)
        ->and(Money::fromDecimal('0.003')->subtract(Money::fromDecimal('0.004'))->toDecimalString())->toBe('-0.001000000000')
        ->and(Money::fromDecimal('0.003')->negate()->toDecimalString())->toBe('-0.003000000000');
});
