<?php

declare(strict_types=1);

namespace App\Services\Reporting;

use App\Models\AiInvocation;
use App\Models\Project;
use App\Services\ModelCatalog\ReasoningEfforts;
use App\Services\Wiki\DecimalAmount;
use Carbon\CarbonImmutable;
use Carbon\Exceptions\InvalidFormatException;
use Illuminate\Database\Query\Builder;
use Illuminate\Support\Facades\DB;

final class ProjectCallReport
{
    private const int LIMIT = 5;

    private const int MAX_SAFE_JS_INTEGER = 9_007_199_254_740_991;

    private const string MODEL_SQL = "COALESCE(NULLIF(i.resolved_model, ''), NULLIF(i.requested_model, ''))";

    public function __construct(
        private readonly ProjectCallAnalytics $analytics,
        private readonly CustomerSpend $spend,
    ) {}

    public function list(Project $project): array
    {
        return $this->withCustomerSpend($this->projectCalls($project), $project)
            ->addSelect('charged.amount as customer_amount')
            ->where(fn (Builder $query) => $query->whereNotNull('chosen.amount')->orWhereNotNull('charged.amount'))
            ->orderByDesc('i.started_at')
            ->orderByDesc('i.id')
            ->limit(self::LIMIT)
            ->get()
            ->map(fn (object $row): array => $this->row($row) + [
                'customer_cost' => CustomerSpend::amount($row->customer_amount),
            ])
            ->all();
    }

    public function history(Project $project, CarbonImmutable $from, CarbonImmutable $to, array $filters, ?array $before): array
    {
        $limit = 30;
        $query = $this->withCustomerSpend($this->filteredHistory($project, $from, $to, $filters), $project)
            ->addSelect(['i.status', 'i.finished_at', 'i.error_code', 'k.name as key_label', 'charged.amount as customer_amount'])
            ->selectRaw("CASE WHEN jsonb_typeof(i.metadata->'reasoning_effort') = 'string' THEN i.metadata->>'reasoning_effort' END AS reasoning_effort")
            ->leftJoin('api_keys as k', fn ($join) => $join
                ->on('k.id', '=', 'i.api_key_id')->on('k.project_id', '=', 'i.project_id'));
        if ($before !== null) {
            $query->whereRaw('(i.started_at, i.id) < (?::timestamptz, ?)', [$before['started_at'], $before['id']]);
        }
        $rows = $query->orderByDesc('i.started_at')->orderByDesc('i.id')->limit($limit + 1)->get();
        $visible = $rows->take($limit);
        $tail = $rows->count() > $limit ? $visible->last() : null;

        return [
            'data' => $visible->map(fn (object $row): array => $this->row($row) + [
                'status' => match ($row->status) {
                    'completed', 'failed', 'cancelled' => $row->status,
                    default => 'other',
                },
                'duration_ms' => $this->durationMs($row->started_at, $row->finished_at),
                'error_code' => $this->errorCode($row->error_code),
                'api_key_label' => $row->key_label,
                'cached_input_tokens' => $this->cachedInputTokens($row),
                'reasoning_effort' => ReasoningEfforts::recorded($row->reasoning_effort),
                'customer_cost' => CustomerSpend::amount($row->customer_amount),
            ])->all(),
            'next_cursor' => $tail === null ? null : $this->encodeCursor($tail),
        ];
    }

    public function analytics(Project $project, CarbonImmutable $from, CarbonImmutable $to, array $filters): array
    {
        $scope = $this->withCustomerSpend($this->filteredHistory($project, $from, $to, $filters), $project);

        return $this->analytics->summarize($scope, $from, $to);
    }

    private function filteredHistory(Project $project, CarbonImmutable $from, CarbonImmutable $to, array $filters): Builder
    {
        $query = $this->window($this->projectCalls($project), $from, $to)
            ->whereNotNull('i.finished_at');
        foreach (['models' => DB::raw(self::MODEL_SQL), 'providers' => 'i.provider', 'api_key_ids' => 'i.api_key_id'] as $name => $column) {
            if (($filters[$name] ?? []) !== []) {
                $query->whereIn($column, $filters[$name]);
            }
        }

        return $query;
    }

    private function withCustomerSpend(Builder $query, Project $project): Builder
    {
        return $query->leftJoinSub($this->spend->invocationAmounts($project->getKey()), 'charged', fn ($join) => $join
            ->on('charged.invocation_id', '=', 'i.id')->on('charged.project_id', '=', 'i.project_id'));
    }

    public function filters(Project $project, CarbonImmutable $from, CarbonImmutable $to): array
    {
        // Only project-scoped filters; never return a provider account or key credential.
        $query = $this->window($this->projectCalls($project), $from, $to)
            ->whereNotNull('i.finished_at');
        $models = (clone $query)->select(DB::raw(self::MODEL_SQL.' AS id'))
            ->whereRaw(self::MODEL_SQL.' IS NOT NULL')->distinct()->orderBy('id')->pluck('id')->all();
        $providers = (clone $query)->select('i.provider')->where('i.provider', '<>', '')
            ->distinct()->orderBy('i.provider')->pluck('provider')->all();

        return ['models' => $models, 'providers' => $providers];
    }

    public function decodeCursor(string $cursor, CarbonImmutable $from, CarbonImmutable $to): ?array
    {
        $raw = base64_decode(strtr($cursor, '-_', '+/'), true);
        $data = $raw === false ? null : json_decode($raw, true, 4);
        if (! is_array($data)
            || array_keys($data) !== ['started_at', 'id']
            || ! is_string($data['started_at'])
            || ! preg_match('/^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}\.[0-9]{6}Z$/D', $data['started_at'])
            || ! is_string($data['id'])
            || ! preg_match(AiInvocation::prefixRegex(), $data['id'])) {
            return null;
        }
        try {
            $at = CarbonImmutable::parse($data['started_at'], 'UTC');
        } catch (InvalidFormatException) {
            return null;
        }

        return $at->toISOString() === $data['started_at'] && $at->gte($from) && $at->lt($to->addDay())
            ? $data
            : null;
    }

    private function encodeCursor(object $row): string
    {
        return rtrim(strtr(base64_encode(json_encode([
            'started_at' => CarbonImmutable::parse($row->started_at, 'UTC')->toISOString(),
            'id' => (string) $row->id,
        ], JSON_THROW_ON_ERROR)), '+/', '-_'), '=');
    }

    private function window(Builder $query, CarbonImmutable $from, CarbonImmutable $to): Builder
    {
        return $query->where('i.started_at', '>=', $from->toIso8601String())
            ->where('i.started_at', '<', $to->addDay()->toIso8601String());
    }

    private function durationMs(string $start, string $finish): ?int
    {
        $ms = CarbonImmutable::parse($start, 'UTC')->diffInMilliseconds(CarbonImmutable::parse($finish, 'UTC'), false);

        return $ms < 0 || $ms > self::MAX_SAFE_JS_INTEGER ? null : (int) $ms;
    }

    private function errorCode(mixed $code): ?string
    {
        return is_string($code) && preg_match('/^(?:http_[1-5][0-9]{2}|provider_outcome_unknown|provider_error|usage_untracked)$/D', $code)
            ? $code
            : null;
    }

    private function projectCalls(Project $project): Builder
    {
        // Match UsageReport: observed provider cost wins over a tariff estimate.
        // This is not the final amount debited from the customer's wallet.
        $observed = DB::table('usage_cost_observations as o')
            ->select(['o.amount', 'o.provenance'])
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

        $query = DB::table('ai_invocations as i')
            ->select(['i.id', 'i.started_at', 'i.provider', 'chosen.amount', 'chosen.currency', 'chosen.provenance as cost_provenance'])
            ->selectRaw(self::MODEL_SQL.' AS model')
            ->selectRaw("i.usage->>'input_tokens' AS input_tokens, i.usage->>'output_tokens' AS output_tokens")
            ->selectRaw("CASE WHEN jsonb_typeof(i.usage->'cached_read_tokens') = 'number' THEN i.usage->>'cached_read_tokens' END AS cached_input_tokens");

        return $query->leftJoinLateral($observed, 'chosen')
            ->where('i.project_id', $project->getKey())
            ->whereRaw('NOT '.InvocationSubmission::NOT_SUBMITTED_SQL);
    }

    private function row(object $row): array
    {
        return [
            'id' => (string) $row->id,
            'started_at' => CarbonImmutable::parse($row->started_at, 'UTC')->toISOString(),
            'model' => $row->model,
            'provider' => (string) $row->provider,
            'input_tokens' => $this->tokenCount($row->input_tokens),
            'output_tokens' => $this->tokenCount($row->output_tokens),
            'cost' => $row->amount === null ? null : [
                'amount' => DecimalAmount::normalize((string) $row->amount),
                'currency' => (string) $row->currency,
            ],
            'cost_provenance' => $row->cost_provenance,
        ];
    }

    private function cachedInputTokens(object $row): ?int
    {
        $cached = $this->tokenCount($row->cached_input_tokens);
        $input = $this->tokenCount($row->input_tokens);

        return $cached !== null && ($input === null || $cached <= $input) ? $cached : null;
    }

    private function tokenCount(mixed $value): ?int
    {
        if (! is_string($value) && ! is_int($value)) {
            return null;
        }

        $count = filter_var($value, FILTER_VALIDATE_INT, ['options' => [
            'min_range' => 0,
            'max_range' => self::MAX_SAFE_JS_INTEGER,
        ]]);

        return $count === false ? null : $count;
    }
}
