<?php

declare(strict_types=1);

namespace App\Services\Billing;

use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\DB;
use Throwable;

final class ModelCostMedianService
{
    private const string CACHE_PREFIX = 'billing:model-cost-medians';

    private const string MEDIAN_SQL = <<<'SQL'
        WITH canonical AS (
            SELECT inv.requested_model AS model,
                   observation.provenance,
                   observation.amount,
                   observation.currency
            FROM ai_invocations AS inv
            JOIN LATERAL (
                SELECT candidate.provenance,
                       candidate.amount,
                       candidate.currency
                FROM usage_cost_observations AS candidate
                WHERE candidate.invocation_id = inv.id
                ORDER BY CASE candidate.provenance
                             WHEN 'provider_reported' THEN 0
                             WHEN 'tariff_calculated' THEN 1
                             ELSE 2
                         END,
                         candidate.observed_at DESC,
                         candidate.id DESC
                LIMIT 1
            ) AS observation ON TRUE
            WHERE inv.provider = 'openrouter'
              AND inv.status IN ('completed', 'failed', 'cancelled', 'outcome_unknown')
        ), eligible AS (
            SELECT model, amount
            FROM canonical
            WHERE provenance = 'provider_reported'
              AND amount IS NOT NULL
              AND amount >= 0
              AND UPPER(currency) IN ('USD', 'EUR')
        ), ranked AS (
            SELECT model,
                   amount,
                   ROW_NUMBER() OVER (PARTITION BY model ORDER BY amount) AS rank_position,
                   COUNT(*) OVER (PARTITION BY model) AS sample_count
            FROM eligible
        )
        SELECT model,
               ROUND(
                   AVG(amount) FILTER (
                       WHERE rank_position IN ((sample_count + 1) / 2, (sample_count + 2) / 2)
                   ),
                   12
               )::text AS median
        FROM ranked
        GROUP BY model
        SQL;

    public function medianFor(string $requestedModel): ?string
    {
        return $this->medians()[$requestedModel] ?? null;
    }

    public function medians(): array
    {
        return $this->cachedMedians() ?? $this->rebuild();
    }

    public function refresh(): array
    {
        return $this->rebuild(strictPublication: true);
    }

    public function cacheKey(): string
    {
        return self::CACHE_PREFIX.':v'.$this->cacheVersion();
    }

    private function cachedMedians(): ?array
    {
        try {
            $payload = Cache::get($this->cacheKey());
        } catch (Throwable) {
            return null;
        }

        if (! is_array($payload)
            || ($payload['version'] ?? null) !== $this->cacheVersion()
            || ! is_string($payload['expires_at'] ?? null)
            || ! is_array($payload['medians'] ?? null)) {
            return null;
        }

        try {
            $expiresAt = CarbonImmutable::parse($payload['expires_at']);

            if (! $expiresAt->isFuture()) {
                return null;
            }
        } catch (Throwable) {
            return null;
        }

        $medians = [];

        foreach ($payload['medians'] as $model => $amount) {
            if (! is_string($model) || trim($model) === '' || ! is_string($amount)) {
                continue;
            }

            try {
                $money = Money::fromDecimal($amount);
            } catch (Throwable) {
                continue;
            }

            if ($money->isNegative()) {
                continue;
            }

            $medians[$model] = $money->toDecimalString();
        }

        return $medians;
    }

    private function rebuild(bool $strictPublication = false): array
    {
        try {
            $rows = DB::select(self::MEDIAN_SQL);
        } catch (Throwable) {
            throw new BillingException('billing_quote_unavailable', 503);
        }

        $medians = [];

        foreach ($rows as $row) {
            $model = $row->model ?? null;
            $median = $row->median ?? null;

            if (! is_string($model) || trim($model) === '' || ! is_string($median)) {
                continue;
            }

            try {
                $money = Money::fromDecimal($median);
            } catch (Throwable) {
                continue;
            }

            if ($money->isNegative()) {
                continue;
            }

            $medians[$model] = $money->toDecimalString();
        }

        $computedAt = CarbonImmutable::now('UTC');
        $expiresAt = $computedAt->addHours($this->cacheTtlHours());

        try {
            $published = Cache::put($this->cacheKey(), [
                'version' => $this->cacheVersion(),
                'computed_at' => $computedAt->toIso8601String(),
                'expires_at' => $expiresAt->toIso8601String(),
                'medians' => $medians,
            ], $expiresAt);
        } catch (Throwable) {
            $published = false;
        }

        if ($strictPublication && ! $published) {
            throw new BillingException('billing_quote_unavailable', 503);
        }

        return $medians;
    }

    private function cacheVersion(): int
    {
        return max(1, (int) config('billing.estimation.cache_version', 1));
    }

    private function cacheTtlHours(): int
    {
        return max(1, (int) config('billing.estimation.cache_ttl_hours', 6));
    }
}
