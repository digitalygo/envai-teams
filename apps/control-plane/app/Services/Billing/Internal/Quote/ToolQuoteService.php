<?php

declare(strict_types=1);

namespace App\Services\Billing\Internal\Quote;

use App\Models\AiInvocation;
use App\Services\Billing\BillingConfig;
use App\Services\Billing\BillingException;
use App\Services\Billing\Money;
use Brick\Math\BigDecimal;
use Brick\Math\RoundingMode;

final class ToolQuoteService
{
    private const array PROVIDERS = ['exa', 'sprites'];

    private const string ZERO = '0.000000000000';

    private const string MINIMUM_HOLD = '0.000000000001';

    private const int CLEANUP_GRACE_MS = 5000;

    public function __construct(private readonly BillingConfig $config) {}

    public function supports(AiInvocation $invocation): bool
    {
        return in_array((string) $invocation->provider, self::PROVIDERS, true);
    }

    public function quote(AiInvocation $invocation): InvocationQuote
    {
        $provider = (string) $invocation->provider;
        $operation = (string) $invocation->requested_model;
        $tariff = $this->tariff($provider, $operation);

        return $provider === 'exa'
            ? $this->exa($operation, $tariff)
            : $this->sprites($operation, $tariff);
    }

    private function tariff(string $provider, string $operation): array
    {
        if (! in_array($provider, self::PROVIDERS, true) || $operation === '') {
            throw new BillingException('billing_quote_unavailable', 503);
        }

        $operations = config('billing_tool_tariffs.'.$provider.'.operations');
        $tariff = is_array($operations) ? ($operations[$operation] ?? null) : null;

        if (! is_array($tariff)
            || ! is_string($tariff['id'] ?? null)
            || $tariff['id'] === ''
            || ! is_string($tariff['version'] ?? null)
            || $tariff['version'] === ''
            || strlen($tariff['id']) > 80
            || strlen($tariff['version']) > 80
            || ! is_string($tariff['currency'] ?? null)
            || ! $this->config->supportsProviderCostCurrency($tariff['currency'])) {
            throw new BillingException('billing_quote_unavailable', 503);
        }

        return $tariff;
    }

    private function exa(string $operation, array $tariff): InvocationQuote
    {
        if (($tariff['unit'] ?? null) !== 'requests'
            || ! $this->decimal($tariff['unit_price'] ?? null)
            || ! $this->decimal($tariff['max_units'] ?? null)) {
            throw new BillingException('billing_quote_unavailable', 503);
        }

        $unitPrice = $this->normalized($tariff['unit_price']);
        $maximumUnits = $this->normalized($tariff['max_units']);
        $maximumAmount = $this->amount($this->multiply($maximumUnits, $unitPrice));

        return new InvocationQuote(
            $maximumAmount,
            0,
            self::ZERO,
            self::ZERO,
            self::ZERO,
            BillingConfig::CURRENCY,
            ['requests' => $unitPrice],
            $this->snapshot('exa', $operation, $tariff, [
                'unit' => 'requests',
                'unit_price' => $unitPrice,
                'max_units' => $maximumUnits,
                'max_amount' => $maximumAmount,
            ]),
        );
    }

    private function sprites(string $operation, array $tariff): InvocationQuote
    {
        foreach (['cpu_ms_price', 'ram_gb_ms_price', 'max_cpu_ms', 'max_ram_gb_ms'] as $field) {
            if (! $this->decimal($tariff[$field] ?? null)) {
                throw new BillingException('billing_quote_unavailable', 503);
            }
        }

        $approximation = $this->approximation($tariff);
        $cpuPrice = $this->normalized($tariff['cpu_ms_price']);
        $ramPrice = $this->normalized($tariff['ram_gb_ms_price']);
        $maximumCpuMs = $this->normalized($tariff['max_cpu_ms']);
        $maximumRamGbMs = $this->normalized($tariff['max_ram_gb_ms']);
        $maximumAmount = $this->amount($this->add(
            $this->multiply($maximumCpuMs, $cpuPrice),
            $this->multiply($maximumRamGbMs, $ramPrice),
        ));

        return new InvocationQuote(
            $maximumAmount,
            0,
            self::ZERO,
            self::ZERO,
            self::ZERO,
            BillingConfig::CURRENCY,
            ['cpu_ms' => $cpuPrice, 'ram_gb_ms' => $ramPrice],
            $this->snapshot('sprites', $operation, $tariff, [
                'cpu_ms_price' => $cpuPrice,
                'ram_gb_ms_price' => $ramPrice,
                'max_cpu_ms' => $maximumCpuMs,
                'max_ram_gb_ms' => $maximumRamGbMs,
                'max_amount' => $maximumAmount,
                ...($approximation === null ? [] : ['approximation' => $approximation]),
            ]),
            $this->toolLimits($maximumCpuMs, $maximumRamGbMs),
        );
    }

    private function approximation(array $tariff): ?array
    {
        if (! array_key_exists('approximation', $tariff)) {
            return null;
        }

        $approximation = $tariff['approximation'];

        if (! is_array($approximation)
            || ! is_string($approximation['basis'] ?? null)
            || $approximation['basis'] === ''
            || strlen($approximation['basis']) > 120
            || ! is_string($approximation['storage'] ?? null)
            || $approximation['storage'] === ''
            || strlen($approximation['storage']) > 40
            || ($approximation['provider_reported'] ?? null) !== false) {
            throw new BillingException('billing_quote_unavailable', 503);
        }

        return [
            'basis' => $approximation['basis'],
            'storage' => $approximation['storage'],
            'provider_reported' => false,
        ];
    }

    private function snapshot(string $provider, string $operation, array $tariff, array $bounded): array
    {
        return [
            'provider' => $provider,
            'operation' => $operation,
            'id' => $tariff['id'],
            'version' => $tariff['version'],
            'currency' => strtoupper((string) $tariff['currency']),
        ] + $bounded;
    }

    private function amount(string $raw): string
    {
        $amount = Money::fromDecimal($raw);

        return $amount->isPositive() ? $amount->toDecimalString() : self::MINIMUM_HOLD;
    }

    private function multiply(string $left, string $right): string
    {
        try {
            return (string) BigDecimal::of($left)
                ->multipliedBy($right)
                ->toScale(Money::SCALE, RoundingMode::Unnecessary);
        } catch (\Throwable) {
            throw new BillingException('billing_quote_unavailable', 503);
        }
    }

    private function add(string $left, string $right): string
    {
        try {
            return (string) BigDecimal::of($left)
                ->plus($right)
                ->toScale(Money::SCALE, RoundingMode::Unnecessary);
        } catch (\Throwable) {
            throw new BillingException('billing_quote_unavailable', 503);
        }
    }

    private function toolLimits(string $maximumCpuMs, string $maximumRamGbMs): array
    {
        try {
            $cpu = BigDecimal::of($maximumCpuMs);
            $ram = BigDecimal::of($maximumRamGbMs)->multipliedBy(2);
            $maximum = $cpu->compareTo($ram) <= 0 ? $cpu : $ram;

            if (! $maximum->isPositive()
                || $maximum->hasNonZeroFractionalPart()
                || $maximum->compareTo((string) self::CLEANUP_GRACE_MS) <= 0) {
                throw new BillingException('billing_quote_unavailable', 503);
            }

            $maxPoweredMs = $maximum->toInt();
        } catch (BillingException $exception) {
            throw $exception;
        } catch (\Throwable) {
            throw new BillingException('billing_quote_unavailable', 503);
        }

        if ($maxPoweredMs <= self::CLEANUP_GRACE_MS) {
            throw new BillingException('billing_quote_unavailable', 503);
        }

        return [
            'max_powered_ms' => $maxPoweredMs,
            'cleanup_grace_ms' => self::CLEANUP_GRACE_MS,
        ];
    }

    private function normalized(string $value): string
    {
        return Money::fromDecimal($value)->toDecimalString();
    }

    private function decimal(mixed $value): bool
    {
        return is_string($value)
            && preg_match('/^(?:0|[1-9][0-9]{0,17})(?:\.[0-9]{1,12})?$/D', $value) === 1
            && $this->positive($value);
    }

    private function positive(string $value): bool
    {
        try {
            return BigDecimal::of($value)->isPositive();
        } catch (\Throwable) {
            return false;
        }
    }
}
