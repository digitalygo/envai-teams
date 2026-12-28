<?php

declare(strict_types=1);

namespace App\Services\Reporting;

use Carbon\CarbonImmutable;
use Illuminate\Database\Query\Builder;
use Illuminate\Support\Facades\DB;
use OverflowException;

final class ProjectCallAnalytics
{
    private const int MAX_SAFE_TOKEN_TOTAL = 9_007_199_254_740_991;

    public function summarize(Builder $scope, CarbonImmutable $from, CarbonImmutable $to): array
    {
        $scopedCalls = $scope->select(['i.started_at', 'charged.amount as customer_amount'])
            ->selectRaw("CASE WHEN chosen.provenance = 'provider_reported' AND chosen.currency IN ('EUR', 'USD') THEN chosen.amount END AS provider_amount")
            ->selectRaw("i.usage->>'input_tokens' AS input_tokens, i.usage->>'output_tokens' AS output_tokens");

        // Match the history's scope before aggregating. Avoid casting a malformed JSON usage value;
        // zero is accepted only from a real observation or an empty day.
        $tokens = DB::query()->fromSub($scopedCalls, 'scoped')
            ->select(['customer_amount', 'provider_amount'])
            ->selectRaw("(started_at AT TIME ZONE 'UTC')::date AS date")
            ->selectRaw("CASE WHEN input_tokens ~ '^(0|[1-9][0-9]{0,15})$' THEN input_tokens::bigint END AS observed_input")
            ->selectRaw("CASE WHEN output_tokens ~ '^(0|[1-9][0-9]{0,15})$' THEN output_tokens::bigint END AS observed_output");

        $rows = DB::transaction(function () use ($tokens) {
            DB::statement("SET LOCAL statement_timeout = '10000ms'");

            return DB::query()->fromSub($tokens, 'tokens')->select('date')->selectRaw(<<<'SQL'
                count(*) AS call_count,
                sum(observed_input) FILTER (WHERE observed_input <= ?) AS input_tokens,
                sum(observed_output) FILTER (WHERE observed_output <= ?) AS output_tokens,
                count(*) FILTER (WHERE observed_input <= ?) AS measured_input_calls,
                count(*) FILTER (WHERE observed_output <= ?) AS measured_output_calls,
                count(customer_amount) AS charged_calls,
                sum(customer_amount) AS customer_amount,
                sum(provider_amount) AS provider_amount
                SQL, array_fill(0, 4, self::MAX_SAFE_TOKEN_TOTAL))->groupBy('date')->get()->keyBy('date');
        });

        $daily = [];
        for ($day = $from; $day->lessThanOrEqualTo($to); $day = $day->addDay()) {
            $date = $day->toDateString();
            $row = $rows->get($date);
            $daily[] = [
                'date' => $date,
                'call_count' => (int) ($row?->call_count ?? 0),
                'input_tokens' => $row === null ? 0 : $this->tokens($row->input_tokens),
                'output_tokens' => $row === null ? 0 : $this->tokens($row->output_tokens),
                'measured_input_calls' => (int) ($row?->measured_input_calls ?? 0),
                'measured_output_calls' => (int) ($row?->measured_output_calls ?? 0),
                'customer_cost' => CustomerSpend::amount($row?->customer_amount),
                'provider_cost' => CustomerSpend::amount($row?->provider_amount),
                'charged_calls' => (int) ($row?->charged_calls ?? 0),
            ];
        }

        return [
            'window' => ['from' => $from->toDateString(), 'to' => $to->toDateString(), 'timezone' => 'UTC'],
            'daily' => $daily,
        ];
    }

    private function tokens(?string $value): ?int
    {
        if ($value === null) {
            return null;
        }
        if ($value > self::MAX_SAFE_TOKEN_TOTAL) {
            throw new OverflowException('The project token total exceeds the supported numeric range.');
        }

        return (int) $value;
    }
}
