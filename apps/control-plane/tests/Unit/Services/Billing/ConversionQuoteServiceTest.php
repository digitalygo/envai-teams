<?php

declare(strict_types=1);

use App\Models\AiInvocation;
use App\Services\Billing\BillingException;
use App\Services\Billing\Internal\Quote\ConversionQuote;
use App\Services\Billing\Internal\Quote\ConversionQuoteService;

function conversionQuoteInvocation(): AiInvocation
{
    return new AiInvocation([
        'provider' => 'mistral',
        'provider_account' => 'account-one',
        'requested_model' => 'mistral-ocr-latest',
    ]);
}

function conversionQuoteTariff(array $overrides = []): array
{
    return array_merge([
        'id' => 'mistral-ocr-pages',
        'version' => '2026-10',
        'provider_account' => 'account-one',
        'model' => 'mistral-ocr-latest',
        'unit' => 'pages_processed',
        'currency' => 'USD',
        'unit_price' => '0.001',
        'minimum_units' => '1',
        'rounding_step' => '1',
    ], $overrides);
}

it('ceils a fractional rounding step and applies the configured maximum', function (): void {
    config()->set('wiki_conversion.mistral.tariff', conversionQuoteTariff([
        'max_units' => '5.1',
        'rounding_step' => '2',
    ]));

    $quote = app(ConversionQuoteService::class)->quote(conversionQuoteInvocation(), []);

    expect($quote->maximumAmount)->toBe('0.006000000000')
        ->and($quote->maxUnits)->toBe('5.1')
        ->and($quote->currency)->toBe('EUR')
        ->and($quote->maxPrice['billable_units'])->toBe('6.000000000000')
        ->and($quote->maxPrice['unit_price'])->toBe('0.001000000000')
        ->and($quote->maxPrice['amount'])->toBe('0.006000000000')
        ->and($quote->maxPrice['currency'])->toBe('USD');
});

it('keeps a tiny fractional step exact', function (): void {
    config()->set('wiki_conversion.mistral.tariff', conversionQuoteTariff([
        'unit_price' => '1',
        'minimum_units' => '0.000000000001',
        'rounding_step' => '0.000000000001',
        'max_units' => '0.000000000001',
    ]));

    $quote = app(ConversionQuoteService::class)->quote(conversionQuoteInvocation(), []);

    expect($quote->maximumAmount)->toBe('0.000000000001')
        ->and($quote->maxPrice['billable_units'])->toBe('0.000000000001')
        ->and($quote->maxPrice['amount'])->toBe('0.000000000001');
});

it('preserves a large maximum amount without truncation', function (): void {
    config()->set('wiki_conversion.mistral.tariff', conversionQuoteTariff([
        'unit_price' => '1',
        'max_units' => '999999999999999999',
    ]));

    $quote = app(ConversionQuoteService::class)->quote(conversionQuoteInvocation(), []);

    expect($quote->maximumAmount)->toBe('999999999999999999.000000000000')
        ->and($quote->maxPrice['billable_units'])->toBe('999999999999999999.000000000000')
        ->and($quote->maxPrice['amount'])->toBe('999999999999999999.000000000000');
});

it('applies the minimum before ceiling the rounding step', function (): void {
    config()->set('wiki_conversion.mistral.tariff', conversionQuoteTariff([
        'max_units' => '1.5',
        'minimum_units' => '2.5',
        'rounding_step' => '1',
    ]));

    $quote = app(ConversionQuoteService::class)->quote(conversionQuoteInvocation(), []);

    expect($quote->maximumAmount)->toBe('0.003000000000')
        ->and($quote->maxPrice['billable_units'])->toBe('3.000000000000');
});

it('rejects a maximum below the measured units', function (): void {
    config()->set('wiki_conversion.mistral.tariff', conversionQuoteTariff([
        'max_units' => '2',
    ]));

    expect(fn (): ConversionQuote => app(ConversionQuoteService::class)
        ->quote(conversionQuoteInvocation(), ['expected_pdf_pages' => 3]))
        ->toThrow(function (BillingException $exception): void {
            expect($exception->errorCode)->toBe('billing_quote_unavailable');
        });
});
