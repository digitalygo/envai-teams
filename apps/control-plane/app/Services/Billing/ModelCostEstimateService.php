<?php

declare(strict_types=1);

namespace App\Services\Billing;

use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\DB;
use Throwable;

final class ModelCostEstimateService
{
    private const string CACHE_PREFIX = 'billing:model-cost-estimates';

    private const string ESTIMATES_SQL = <<<'SQL'
        WITH known AS (
            SELECT inv.requested_model AS model,
                   CASE WHEN inv.metadata->>'reasoning_effort' IN ('default', 'none', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max')
                        THEN inv.metadata->>'reasoning_effort' END AS reasoning,
                   CASE WHEN settlement.settled_amount IS NOT NULL THEN settlement.settled_amount
                        WHEN inv.metadata->'billing_tariff'->>'source' IS DISTINCT FROM 'envai_model_catalog_v1' THEN observation.amount
                        END AS amount
            FROM ai_invocations AS inv
            JOIN LATERAL (
                SELECT candidate.id, candidate.provenance, candidate.amount, candidate.currency
                FROM usage_cost_observations AS candidate
                WHERE candidate.invocation_id = inv.id
                ORDER BY CASE candidate.provenance
                             WHEN 'provider_reported' THEN 0
                             WHEN 'tariff_calculated' THEN 1
                             ELSE 2
                         END,
                         candidate.observed_at DESC, candidate.id DESC
                LIMIT 1
            ) AS observation ON TRUE
            LEFT JOIN LATERAL (
                SELECT reservation.settled_amount
                FROM billing_reservations AS reservation
                WHERE reservation.invocation_id = inv.id
                  AND reservation.status = 'settled'
                  AND reservation.settlement_source_id = observation.id
                  AND reservation.settled_amount >= 0
                ORDER BY reservation.settled_at DESC, reservation.id DESC
                LIMIT 1
            ) AS settlement ON TRUE
            WHERE inv.provider = 'openrouter'
              AND inv.requested_model IS NOT NULL
              AND inv.status = 'completed'
              AND observation.provenance = 'provider_reported'
              AND observation.amount > 0
              AND UPPER(observation.currency) IN ('USD', 'EUR')
        )
        SELECT model, reasoning, GROUPING(reasoning) AS aggregate, COUNT(*) AS sample_count,
               (percentile_disc(0.25) WITHIN GROUP (ORDER BY amount))::text AS p25,
               (percentile_disc(0.75) WITHIN GROUP (ORDER BY amount))::text AS p75,
               (percentile_disc(0.95) WITHIN GROUP (ORDER BY amount))::text AS p95
        FROM known
        WHERE amount IS NOT NULL
        GROUP BY GROUPING SETS ((model), (model, reasoning))
        HAVING GROUPING(reasoning) = 1 OR reasoning IS NOT NULL
        SQL;

    public static function reasoningEffort(mixed $value): ?string
    {
        return is_string($value) && in_array($value, ['default', 'none', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max'], true)
            ? $value
            : null;
    }

    public function p95For(string $model, ?string $reasoning): ?string
    {
        if ($reasoning === null) {
            return null;
        }

        return $this->estimates()[$model]['by_reasoning'][$reasoning]['p95'] ?? null;
    }

    public function estimates(): array
    {
        try {
            $cached = Cache::get($this->cacheKey());
        } catch (Throwable) {
            $cached = null;
        }

        return is_array($cached) ? $cached : $this->refresh();
    }

    public function refresh(bool $strictPublication = false): array
    {
        try {
            $rows = DB::select(self::ESTIMATES_SQL);
        } catch (Throwable) {
            throw new BillingException('billing_quote_unavailable', 503);
        }

        $models = [];

        foreach ($rows as $row) {
            if (! is_string($row->model) || $row->model === '') {
                continue;
            }

            $models[$row->model] ??= [
                'currency' => BillingConfig::CURRENCY,
                'aggregate' => ['status' => 'insufficient_data'],
                'by_reasoning' => [],
            ];

            if ((int) $row->aggregate === 1) {
                $models[$row->model]['aggregate'] = $this->stats($row);
            } elseif (self::reasoningEffort($row->reasoning) !== null) {
                $models[$row->model]['by_reasoning'][$row->reasoning] = $this->stats($row);
            }
        }

        $models = $this->bands($models);

        try {
            $published = Cache::put(
                $this->cacheKey(),
                $models,
                CarbonImmutable::now('UTC')->addHours(max(1, (int) config('billing.estimation.cache_ttl_hours', 6))),
            );
        } catch (Throwable) {
            $published = false;
        }

        if ($strictPublication && ! $published) {
            throw new BillingException('billing_quote_unavailable', 503);
        }

        return $models;
    }

    private function stats(object $row): array
    {
        if ((int) $row->sample_count < 10) {
            return ['status' => 'insufficient_data'];
        }

        return [
            'status' => 'available',
            'p25' => Money::fromDecimal($row->p25)->toDecimalString(),
            'p75' => Money::fromDecimal($row->p75)->toDecimalString(),
            'p95' => Money::fromDecimal($row->p95)->toDecimalString(),
        ];
    }

    private function bands(array $models): array
    {
        $reference = array_values(array_filter(array_map(fn (array $model) => isset($model['aggregate']['p95'])
            ? Money::fromDecimal($model['aggregate']['p95'])
            : null, $models)));
        usort($reference, fn (Money $a, Money $b): int => $a->compare($b));

        if ($reference === []) {
            return $models;
        }

        $count = count($reference);
        $bounds = [
            'low' => $reference[intdiv($count + 3, 4) - 1],
            'medium' => $reference[intdiv($count + 1, 2) - 1],
            'high' => $reference[intdiv(3 * $count + 3, 4) - 1],
        ];

        foreach ($models as &$model) {
            $model['aggregate'] = $this->band($model['aggregate'], $bounds);
            foreach ($model['by_reasoning'] as &$estimate) {
                $estimate = $this->band($estimate, $bounds);
            }
            unset($estimate);
        }
        unset($model);

        return $models;
    }

    private function band(array $estimate, array $bounds): array
    {
        if (! isset($estimate['p95'])) {
            return $estimate;
        }

        $cost = Money::fromDecimal($estimate['p95']);

        foreach ($bounds as $band => $threshold) {
            if ($cost->compare($threshold) <= 0) {
                return [...$estimate, 'band' => $band];
            }
        }

        return [...$estimate, 'band' => 'very_high'];
    }

    private function cacheKey(): string
    {
        return self::CACHE_PREFIX.':v'.max(1, (int) config('billing.estimation.cache_version', 1));
    }
}
