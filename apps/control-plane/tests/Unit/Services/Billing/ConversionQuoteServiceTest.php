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
        'requested_model' => 'mistral-ocr-4-1',
    ]);
}

function conversionQuoteTariff(array $overrides = []): array
{
    return array_merge([
        'id' => 'mistral-ocr-pages',
        'version' => '2026-10',
        'provider_account' => 'account-one',
        'model' => 'mistral-ocr-4-1',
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

function conversionQuoteElevenLabsInvocation(): AiInvocation
{
    return new AiInvocation([
        'provider' => 'elevenlabs',
        'provider_account' => 'account-one',
        'requested_model' => 'scribe_v2',
    ]);
}

function conversionQuoteAudioTariff(array $overrides = []): array
{
    return array_merge([
        'id' => 'elevenlabs-scribe-v2-file',
        'version' => 'scribe-v2-file-2026-11-v1',
        'provider_account' => 'account-one',
        'model' => 'scribe_v2',
        'unit' => 'audio_duration_secs',
        'currency' => 'USD',
        'unit_price' => '0.22',
        'price_unit_denominator' => '3600',
        'minimum_units' => '1',
        'rounding_step' => '1',
    ], $overrides);
}

it('prices an exact measured hour through the unit denominator without per second drift', function (): void {
    config()->set('wiki_conversion.elevenlabs.tariff', conversionQuoteAudioTariff());

    $quote = app(ConversionQuoteService::class)->quote(
        conversionQuoteElevenLabsInvocation(),
        ['audio' => ['duration_seconds' => '3600']],
    );

    expect($quote->maximumAmount)->toBe('0.220000000000')
        ->and($quote->maxPrice['billable_units'])->toBe('3600.000000000000')
        ->and($quote->maxPrice['price_unit_denominator'])->toBe('3600')
        ->and($quote->maxPrice['amount'])->toBe('0.220000000000');
});

it('ceils the bounded amount of a repeating denominator division', function (): void {
    config()->set('wiki_conversion.elevenlabs.tariff', conversionQuoteAudioTariff());

    $quote = app(ConversionQuoteService::class)->quote(
        conversionQuoteElevenLabsInvocation(),
        ['audio' => ['duration_seconds' => '3631']],
    );

    expect($quote->maximumAmount)->toBe('0.221894444445')
        ->and($quote->maxPrice['units'])->toBe('3631');
});

it('bills the shipped scribe tariff at actual duration precision without a whole second charge', function (string $seconds, string $billable, string $amount): void {
    config()->set('wiki_conversion.elevenlabs.tariff', conversionQuoteAudioTariff([
        'minimum_units' => '0',
        'rounding_step' => '0.000000000001',
    ]));

    $quote = app(ConversionQuoteService::class)->quote(
        conversionQuoteElevenLabsInvocation(),
        ['audio' => ['duration_seconds' => $seconds]],
    );

    expect($quote->maxPrice['billable_units'])->toBe($billable)
        ->and($quote->maxPrice['amount'])->toBe($amount)
        ->and($quote->maximumAmount)->toBe($amount);
})->with([
    'tenth of a second' => ['0.1', '0.100000000000', '0.000006111112'],
    'one and a half seconds' => ['1.5', '1.500000000000', '0.000091666667'],
    'exact hour' => ['3600', '3600.000000000000', '0.220000000000'],
]);

it('allows a zero minimum for actual duration precision while keeping price and step positive', function (array $overrides, bool $valid): void {
    config()->set('wiki_conversion.elevenlabs.tariff', conversionQuoteAudioTariff([
        'minimum_units' => '0',
        'rounding_step' => '0.000000000001',
        ...$overrides,
    ]));

    if (! $valid) {
        expect(fn (): ConversionQuote => app(ConversionQuoteService::class)
            ->quote(conversionQuoteElevenLabsInvocation(), ['audio' => ['duration_seconds' => '3600']]))
            ->toThrow(function (BillingException $exception): void {
                expect($exception->errorCode)->toBe('billing_quote_unavailable');
            });

        return;
    }

    $quote = app(ConversionQuoteService::class)->quote(
        conversionQuoteElevenLabsInvocation(),
        ['audio' => ['duration_seconds' => '3600']],
    );

    expect($quote->maxPrice['billable_units'])->toBe('3600.000000000000')
        ->and($quote->maximumAmount)->toBe('0.220000000000');
})->with([
    'zero minimum accepted' => [[], true],
    'zero unit price rejected' => [['unit_price' => '0'], false],
    'zero rounding step rejected' => [['rounding_step' => '0'], false],
]);

it('keeps a tariff without a denominator on the per unit multiplication path', function (): void {
    config()->set('wiki_conversion.elevenlabs.tariff', conversionQuoteAudioTariff([
        'unit_price' => '0.001',
        'price_unit_denominator' => null,
    ]));

    $quote = app(ConversionQuoteService::class)->quote(
        conversionQuoteElevenLabsInvocation(),
        ['audio' => ['duration_seconds' => '3600']],
    );

    expect($quote->maximumAmount)->toBe('3.600000000000')
        ->and($quote->maxPrice['price_unit_denominator'])->toBe('1');
});

it('rejects a non positive denominator', function (string $denominator): void {
    config()->set('wiki_conversion.elevenlabs.tariff', conversionQuoteAudioTariff([
        'price_unit_denominator' => $denominator,
    ]));

    expect(fn (): ConversionQuote => app(ConversionQuoteService::class)
        ->quote(conversionQuoteElevenLabsInvocation(), ['audio' => ['duration_seconds' => '3600']]))
        ->toThrow(function (BillingException $exception): void {
            expect($exception->errorCode)->toBe('billing_quote_unavailable');
        });
})->with(['0', '0.0', '3600.0000000000001', 'abc']);

it('rejects a tariff whose account or model does not match the invocation', function (array $overrides): void {
    config()->set('wiki_conversion.mistral.tariff', conversionQuoteTariff($overrides));

    expect(fn (): ConversionQuote => app(ConversionQuoteService::class)
        ->quote(conversionQuoteInvocation(), ['expected_pdf_pages' => 3]))
        ->toThrow(function (BillingException $exception): void {
            expect($exception->errorCode)->toBe('billing_quote_unavailable');
        });
})->with([
    'account' => [['provider_account' => 'account-two']],
    'model' => [['model' => 'mistral-ocr-3-latest']],
]);

it('fails closed for measured known zero units instead of quoting a free conversion', function (): void {
    config()->set('wiki_conversion.mistral.tariff', conversionQuoteTariff([
        'unit_price' => '0.004',
        'minimum_units' => '0',
        'rounding_step' => '1',
    ]));

    expect(fn (): ConversionQuote => app(ConversionQuoteService::class)
        ->quote(conversionQuoteInvocation(), ['expected_pdf_pages' => 0]))
        ->toThrow(function (BillingException $exception): void {
            expect($exception->errorCode)->toBe('billing_quote_unavailable');
        });
});

it('keeps the technical minimum hold when a positive bound prices to zero', function (): void {
    config()->set('wiki_conversion.mistral.tariff', conversionQuoteTariff([
        'unit_price' => '0.000000000001',
        'minimum_units' => '0.000000000001',
        'rounding_step' => '0.000000000001',
        'max_units' => '0.000000000001',
    ]));

    $quote = app(ConversionQuoteService::class)->quote(conversionQuoteInvocation(), []);

    expect($quote->maximumAmount)->toBe('0.000000000001');
});

it('fails closed without measured units and without a configured upper bound', function (): void {
    config()->set('wiki_conversion.mistral.tariff', conversionQuoteTariff([
        'unit_price' => '0.004',
        'max_units' => null,
    ]));

    expect(fn (): ConversionQuote => app(ConversionQuoteService::class)
        ->quote(conversionQuoteInvocation(), []))
        ->toThrow(function (BillingException $exception): void {
            expect($exception->errorCode)->toBe('billing_quote_unavailable');
        });
});
