<?php

declare(strict_types=1);

namespace App\Services\Billing\Internal\Quote;

use App\Models\AiInvocation;
use App\Services\Billing\BillingConfig;
use App\Services\Billing\BillingException;
use App\Services\Billing\Money;
use Brick\Math\BigDecimal;
use Brick\Math\RoundingMode;

final class ConversionQuoteService
{
    public function __construct(private readonly BillingConfig $config) {}

    public function quote(AiInvocation $invocation, array $attemptMetadata): ConversionQuote
    {
        $provider = (string) $invocation->provider;
        $unit = $this->unit($provider);
        $tariff = $this->matchedTariff($invocation, config('wiki_conversion.'.$provider.'.tariff'));
        $denominator = (string) ($tariff['price_unit_denominator'] ?? '1');
        $measured = $this->measuredUnits($provider, $attemptMetadata);
        $measuredValue = $measured === null ? null : BigDecimal::of($measured);
        $maximum = $this->decimal($tariff['max_units'] ?? null, true)
            ? (string) $tariff['max_units']
            : $measured;
        $maximumValue = $maximum === null ? null : BigDecimal::of($maximum);

        if ($maximumValue === null
            || ! $maximumValue->isPositive()
            || ($measuredValue !== null && $maximumValue->compareTo($measuredValue) < 0)) {
            throw new BillingException('billing_quote_unavailable', 503);
        }

        $minimum = BigDecimal::of((string) $tariff['minimum_units']);
        $step = BigDecimal::of((string) $tariff['rounding_step']);
        $billable = $maximumValue->compareTo($minimum) < 0 ? $minimum : $maximumValue;
        $blocks = $billable->quotient($step);

        if ($blocks->multipliedBy($step)->compareTo($billable) < 0) {
            $blocks = $blocks->plus(1);
        }

        $billable = $blocks->multipliedBy($step)->toScale(Money::SCALE, RoundingMode::Unnecessary);
        $product = $billable->multipliedBy((string) $tariff['unit_price']);
        $amount = $denominator === '1'
            ? $product->toScale(Money::SCALE, RoundingMode::Down)
            : $product->dividedBy($denominator, Money::SCALE, RoundingMode::Up);

        try {
            $maximumAmount = Money::fromDecimal((string) $amount)->toDecimalString();
        } catch (BillingException) {
            throw new BillingException('billing_quote_unavailable', 503);
        }

        if (! Money::fromDecimal($maximumAmount)->isPositive()) {
            $maximumAmount = '0.000000000001';
        }

        return new ConversionQuote(
            $maximumAmount,
            BillingConfig::CURRENCY,
            $tariff['id'],
            $tariff['version'],
            $unit,
            $maximum,
            [
                'units' => $maximum,
                'billable_units' => (string) $billable,
                'unit_price' => Money::fromDecimal((string) $tariff['unit_price'])->toDecimalString(),
                'price_unit_denominator' => $denominator,
                'amount' => $maximumAmount,
                'tariff_id' => $tariff['id'],
                'tariff_version' => $tariff['version'],
                'currency' => strtoupper($tariff['currency']),
            ],
        );
    }

    public function matchedTariff(AiInvocation $invocation, mixed $tariff): array
    {
        $provider = (string) $invocation->provider;
        $unit = $this->unit($provider);

        if (! is_array($tariff)
            || ($tariff['provider_account'] ?? null) !== $invocation->provider_account
            || ($tariff['model'] ?? null) !== $invocation->requested_model
            || ($tariff['unit'] ?? null) !== $unit
            || ! is_string($tariff['id'] ?? null)
            || $tariff['id'] === ''
            || ! is_string($tariff['version'] ?? null)
            || $tariff['version'] === ''
            || ! is_string($tariff['currency'] ?? null)
            || ! $this->config->supportsProviderCostCurrency($tariff['currency'])) {
            throw new BillingException('billing_quote_unavailable', 503);
        }

        foreach (['unit_price' => true, 'minimum_units' => false, 'rounding_step' => true] as $field => $positive) {
            if (! $this->decimal($tariff[$field] ?? null, $positive)) {
                throw new BillingException('billing_quote_unavailable', 503);
            }
        }

        $denominator = $tariff['price_unit_denominator'] ?? null;

        if ($denominator !== null && ! $this->decimal($denominator, true)) {
            throw new BillingException('billing_quote_unavailable', 503);
        }

        return $tariff;
    }

    private function unit(string $provider): string
    {
        return match ($provider) {
            'mistral' => 'pages_processed',
            'elevenlabs' => 'audio_duration_secs',
            default => throw new BillingException('billing_quote_unavailable', 503),
        };
    }

    private function measuredUnits(string $provider, array $metadata): ?string
    {
        $value = match ($provider) {
            'mistral' => $metadata['expected_pdf_pages'] ?? null,
            'elevenlabs' => $metadata['audio']['duration_seconds'] ?? null,
            default => null,
        };

        if (is_int($value) && $value > 0) {
            return (string) $value;
        }

        return $this->decimal($value, true) ? (string) $value : null;
    }

    private function decimal(mixed $value, bool $positive): bool
    {
        if (! is_string($value) || preg_match('/^(?:0|[1-9][0-9]{0,17})(?:\.[0-9]{1,12})?$/D', $value) !== 1) {
            return false;
        }

        try {
            return ! $positive || BigDecimal::of($value)->isPositive();
        } catch (\Throwable) {
            return false;
        }
    }
}
