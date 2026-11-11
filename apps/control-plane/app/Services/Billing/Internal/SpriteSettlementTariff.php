<?php

declare(strict_types=1);

namespace App\Services\Billing\Internal;

use App\Models\AiInvocation;
use App\Models\UsageCostObservation;
use App\Services\Billing\BillingConfig;
use App\Services\Billing\Money;
use Brick\Math\BigDecimal;
use Brick\Math\BigInteger;

final class SpriteSettlementTariff
{
    private const string PROVIDER = 'sprites';

    public function __construct(private readonly BillingConfig $config) {}

    public function materialize(AiInvocation $invocation): void
    {
        if ((string) $invocation->provider !== self::PROVIDER
            || ! $this->finalSource($invocation)) {
            return;
        }

        $snapshot = $invocation->metadata['billing_tariff'] ?? null;

        if (! is_array($snapshot)
            || ($snapshot['provider'] ?? null) !== self::PROVIDER
            || ! $this->snapshotValid($snapshot)) {
            return;
        }

        $observations = UsageCostObservation::query()->where('invocation_id', $invocation->getKey());

        if ((clone $observations)->where('provenance', 'provider_reported')->exists()) {
            return;
        }

        $latest = $observations->orderByDesc('observed_at')->orderByDesc('id')->first();

        if ($latest === null) {
            return;
        }

        $units = $this->units($latest->units);

        if ($units === null) {
            return;
        }

        $key = 'sprite_tariff:'.$snapshot['id'].':'.$snapshot['version'];

        if (UsageCostObservation::query()
            ->where('invocation_id', $invocation->getKey())
            ->where('observation_key', $key)
            ->exists()) {
            return;
        }

        $amount = $this->amount($units, $snapshot);

        if ($amount === null) {
            return;
        }

        $evidence = [
            'provenance' => 'tariff_calculated',
            'currency' => strtoupper((string) $snapshot['currency']),
            'amount' => $amount,
            'tariff_id' => $snapshot['id'],
            'tariff_version' => $snapshot['version'],
            'units' => $units,
            'formula' => $this->formula($units, $snapshot),
        ];

        UsageCostObservation::query()->create($evidence + [
            'invocation_id' => $invocation->getKey(),
            'observation_key' => $key,
            'payload_hash' => hash('sha256', json_encode($evidence, JSON_THROW_ON_ERROR)),
            'observed_at' => now(),
        ]);
    }

    private function finalSource(AiInvocation $invocation): bool
    {
        return in_array((string) $invocation->status, ['completed', 'failed'], true)
            && (string) $invocation->error_code !== 'owner_lease_expired';
    }

    private function snapshotValid(array $snapshot): bool
    {
        foreach (['id', 'version'] as $field) {
            if (! is_string($snapshot[$field] ?? null) || $snapshot[$field] === '' || strlen($snapshot[$field]) > 80) {
                return false;
            }
        }

        if (! is_string($snapshot['currency'] ?? null) || ! $this->config->supportsProviderCostCurrency($snapshot['currency'])) {
            return false;
        }

        foreach (['cpu_ms_price', 'ram_gb_ms_price', 'max_cpu_ms', 'max_ram_gb_ms'] as $field) {
            if (! is_string($snapshot[$field] ?? null)
                || preg_match('/^(?:0|[1-9][0-9]{0,17})(?:\.[0-9]{1,12})?$/D', $snapshot[$field]) !== 1
                || ! $this->positiveDecimal($snapshot[$field])) {
                return false;
            }
        }

        return true;
    }

    private function positiveDecimal(string $value): bool
    {
        try {
            return BigDecimal::of($value)->isPositive();
        } catch (\Throwable) {
            return false;
        }
    }

    private function units(mixed $raw): ?array
    {
        if (! is_array($raw)) {
            return null;
        }

        $cpuMs = $this->unit($raw['sprite_ms'] ?? null);
        $ramGbMs = $this->unit($raw['sprite_ram_gb_ms'] ?? null);

        if ($cpuMs === null || $ramGbMs === null) {
            return null;
        }

        return ['sprite_ms' => $cpuMs, 'sprite_ram_gb_ms' => $ramGbMs];
    }

    private function unit(mixed $value): ?int
    {
        if (is_int($value)) {
            $raw = (string) $value;
        } elseif (is_string($value) && preg_match('/^(?:0|[1-9][0-9]{0,18})$/D', $value) === 1) {
            $raw = $value;
        } else {
            return null;
        }

        try {
            $units = BigInteger::of($raw);

            if ($units->isNegative() || $units->compareTo(BigInteger::of(PHP_INT_MAX)) > 0) {
                return null;
            }

            return $units->toInt();
        } catch (\Throwable) {
            return null;
        }
    }

    private function overrun(array $units, array $snapshot): bool
    {
        try {
            return BigDecimal::of((string) $units['sprite_ms'])->compareTo($snapshot['max_cpu_ms']) > 0
                || BigDecimal::of((string) $units['sprite_ram_gb_ms'])->compareTo($snapshot['max_ram_gb_ms']) > 0;
        } catch (\Throwable) {
            return false;
        }
    }

    private function formula(array $units, array $snapshot): array
    {
        $formula = [
            'cpu_ms' => $units['sprite_ms'],
            'cpu_ms_price' => $snapshot['cpu_ms_price'],
            'ram_gb_ms' => $units['sprite_ram_gb_ms'],
            'ram_gb_ms_price' => $snapshot['ram_gb_ms_price'],
            'overrun' => $this->overrun($units, $snapshot),
        ];

        if (is_array($snapshot['approximation'] ?? null)) {
            $formula['approximation'] = $snapshot['approximation'];
        }

        return $formula;
    }

    private function amount(array $units, array $snapshot): ?string
    {
        try {
            $total = BigDecimal::of((string) $units['sprite_ms'])
                ->multipliedBy($snapshot['cpu_ms_price'])
                ->plus(BigDecimal::of((string) $units['sprite_ram_gb_ms'])->multipliedBy($snapshot['ram_gb_ms_price']));

            return Money::fromDecimal((string) $total)->toDecimalString();
        } catch (\Throwable) {
            return null;
        }
    }
}
