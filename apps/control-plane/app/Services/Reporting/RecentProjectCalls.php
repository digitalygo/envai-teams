<?php

declare(strict_types=1);

namespace App\Services\Reporting;

use App\Models\Project;
use App\Services\Wiki\DecimalAmount;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;

final class RecentProjectCalls
{
    private const int LIMIT = 5;

    public function list(Project $project): array
    {
        // Match UsageReport: observed provider cost wins over a tariff estimate.
        // This is not the final amount debited from the customer's wallet.
        $observed = DB::table('usage_cost_observations as o')
            ->select('o.amount')
            ->selectRaw('UPPER(o.currency) AS currency')
            ->whereColumn('o.invocation_id', 'i.id')
            ->whereIn('o.provenance', ['provider_reported', 'tariff_calculated'])
            ->where('o.amount', '>=', '0')
            ->where('o.amount', '<', '1000000000000000000')
            ->whereRaw("o.currency ~ '^[A-Za-z]{3}$'")
            ->whereRaw("UPPER(o.currency) <> 'XXX'")
            ->orderByRaw("(o.provenance = 'provider_reported') DESC")
            ->orderByDesc('o.observed_at')
            ->orderByDesc('o.id')
            ->limit(1);

        return DB::table('ai_invocations as i')
            ->select(['i.id', 'i.started_at', 'i.provider', 'chosen.amount', 'chosen.currency'])
            ->selectRaw("COALESCE(NULLIF(i.resolved_model, ''), NULLIF(i.requested_model, '')) AS model")
            ->selectRaw("i.usage->>'input_tokens' AS input_tokens, i.usage->>'output_tokens' AS output_tokens")
            ->joinLateral($observed, 'chosen')
            ->where('i.project_id', $project->getKey())
            ->whereRaw('NOT '.InvocationSubmission::NOT_SUBMITTED_SQL)
            ->orderByDesc('i.started_at')
            ->orderByDesc('i.id')
            ->limit(self::LIMIT)
            ->get()
            ->map(fn (object $row): array => [
                'id' => (string) $row->id,
                'started_at' => CarbonImmutable::parse($row->started_at, 'UTC')->toISOString(),
                'model' => $row->model,
                'provider' => (string) $row->provider,
                'input_tokens' => $this->tokenCount($row->input_tokens),
                'output_tokens' => $this->tokenCount($row->output_tokens),
                'cost' => [
                    'amount' => DecimalAmount::normalize((string) $row->amount),
                    'currency' => (string) $row->currency,
                ],
            ])
            ->all();
    }

    private function tokenCount(mixed $value): ?int
    {
        if (! is_string($value) && ! is_int($value)) {
            return null;
        }

        $count = filter_var($value, FILTER_VALIDATE_INT, ['options' => [
            'min_range' => 0,
            'max_range' => 9_007_199_254_740_991,
        ]]);

        return $count === false ? null : $count;
    }
}
