<?php

declare(strict_types=1);

namespace App\Services\Reporting;

use App\Models\Company;
use App\Models\Project;
use App\Services\Wiki\DecimalAmount;
use Carbon\CarbonImmutable;
use Illuminate\Pagination\LengthAwarePaginator;
use Illuminate\Support\Facades\DB;

final class UsageReport
{
    public function __construct(private readonly CustomerSpend $customerSpend) {}

    public function project(
        Project $project,
        CarbonImmutable $from,
        CarbonImmutable $to,
        ?string $apiKeyId,
        int $page,
        int $perPage,
    ): LengthAwarePaginator {
        return $this->report(
            'i.project_id = ?',
            [$project->getKey()],
            'm.project_id = ?',
            [$project->getKey()],
            'c.project_id = ?',
            [$project->getKey()],
            $from,
            $to,
            $apiKeyId,
            $page,
            $perPage,
            false,
        );
    }

    public function company(
        Company $company,
        CarbonImmutable $from,
        CarbonImmutable $to,
        ?string $projectId,
        ?string $apiKeyId,
        int $page,
        int $perPage,
    ): LengthAwarePaginator {
        $scope = 'i.project_id IN (SELECT id FROM projects WHERE company_id = ?)';
        $bindings = [$company->getKey()];

        if ($projectId !== null) {
            $scope .= ' AND i.project_id = ?';
            $bindings[] = $projectId;
        }

        return $this->report(
            $scope,
            $bindings,
            'm.project_id IN (SELECT id FROM projects WHERE company_id = ?)'.($projectId === null ? '' : ' AND m.project_id = ?'),
            $bindings,
            'c.project_id IN (SELECT id FROM projects WHERE company_id = ?)'.($projectId === null ? '' : ' AND c.project_id = ?'),
            $bindings,
            $from,
            $to,
            $apiKeyId,
            $page,
            $perPage,
            true,
        );
    }

    private function report(
        string $invocationScope,
        array $invocationBindings,
        string $mediaScope,
        array $mediaBindings,
        string $completionScope,
        array $completionBindings,
        CarbonImmutable $from,
        CarbonImmutable $to,
        ?string $apiKeyId,
        int $page,
        int $perPage,
        bool $groupByProject,
    ): LengthAwarePaginator {
        $days = $this->days($from, $to);
        $rows = [];

        foreach ($days as $day) {
            $rows[$day] = $this->emptyDay($day, $groupByProject);
        }

        $start = $from->startOfDay()->utc()->toDateTimeString();
        $end = $to->addDay()->startOfDay()->utc()->toDateTimeString();

        $charged = $this->customerSpend->invocationAmounts();
        $invocationSql = 'SELECT i.project_id, (i.started_at AT TIME ZONE \'UTC\')::date::text AS day, i.api_key_id, chosen.currency,
                count(*) FILTER (WHERE NOT submission.not_submitted) AS invocation_count,
                count(*) FILTER (WHERE NOT submission.not_submitted AND chosen.amount IS NULL) AS unknown_invocations,
                count(*) FILTER (WHERE submission.not_submitted) AS not_submitted_invocations,
                sum(chosen.amount) AS amount,
                sum(chosen.amount) FILTER (WHERE NOT submission.not_submitted AND chosen.provenance = \'provider_reported\' AND UPPER(chosen.currency) IN (\'EUR\', \'USD\') AND chosen.amount >= 0 AND chosen.amount < 1000000000000000000) AS provider_amount,
                sum(charged.amount) FILTER (WHERE NOT submission.not_submitted) AS customer_amount
            FROM ai_invocations i
            LEFT JOIN LATERAL (
                SELECT o.currency, o.amount, o.provenance
                FROM usage_cost_observations o
                WHERE o.invocation_id = i.id
                  AND o.provenance IN (\'provider_reported\', \'tariff_calculated\')
                  AND o.amount IS NOT NULL
                ORDER BY (o.provenance = \'provider_reported\') DESC, o.observed_at DESC, o.id DESC
                LIMIT 1
            ) chosen ON TRUE
            LEFT JOIN ('.$charged->toSql().') charged ON charged.project_id = i.project_id AND charged.invocation_id = i.id
            CROSS JOIN LATERAL (SELECT '.InvocationSubmission::NOT_SUBMITTED_SQL.' AS not_submitted) submission
            WHERE '.$invocationScope.' AND i.started_at >= ? AND i.started_at < ?';

        $invocationParams = [...$charged->getBindings(), ...$invocationBindings, $start, $end];

        if ($apiKeyId !== null) {
            $invocationSql .= ' AND i.api_key_id = ?';
            $invocationParams[] = $apiKeyId;
        }

        $invocationSql .= ' GROUP BY i.project_id, day, i.api_key_id, chosen.currency';

        foreach (DB::select($invocationSql, $invocationParams) as $row) {
            $this->applyInvocation($rows[$row->day], $row, $groupByProject);
        }

        $completionSql = 'SELECT c.project_id, c.started_at::date::text AS day, c.api_key_id, count(*) AS completions
            FROM completions c
            WHERE '.$completionScope.' AND c.started_at >= ? AND c.started_at < ?';
        $completionParams = [...$completionBindings, $start, $end];

        if ($apiKeyId !== null) {
            $completionSql .= ' AND c.api_key_id = ?';
            $completionParams[] = $apiKeyId;
        }

        $completionSql .= ' GROUP BY c.project_id, day, c.api_key_id';

        foreach (DB::select($completionSql, $completionParams) as $row) {
            $this->applyCompletion($rows[$row->day], $row, $groupByProject);
        }

        $mediaSql = 'SELECT m.project_id, m.admission_day::text AS day, m.api_key_id, m.currency, m.cost_category,
                sum(m.priced_total) AS amount,
                sum(m.priced_observations) AS priced_observations,
                sum(m.unknown_observations) AS unknown_observations
            FROM media_billing_aggregates m
            WHERE '.$mediaScope.' AND m.admission_day >= ? AND m.admission_day <= ?';
        $mediaParams = [...$mediaBindings, $from->toDateString(), $to->toDateString()];

        if ($apiKeyId !== null) {
            $mediaSql .= ' AND m.api_key_id = ?';
            $mediaParams[] = $apiKeyId;
        }

        $mediaChargesSql = 'SELECT m.admission_day::text AS day, sum(m.priced_total) AS amount
            FROM billing_media_aggregates m
            WHERE '.$mediaScope." AND m.admission_day >= ? AND m.admission_day <= ?
                AND m.currency = 'EUR' AND m.priced_observations > 0";

        if ($apiKeyId !== null) {
            $mediaChargesSql .= ' AND m.api_key_id = ?';
        }

        foreach (DB::select($mediaChargesSql.' GROUP BY m.admission_day', $mediaParams) as $row) {
            $rows[$row->day]['media']['customer_cost'] = CustomerSpend::amount($row->amount);
        }

        $mediaSql .= ' GROUP BY m.project_id, m.admission_day, m.api_key_id, m.currency, m.cost_category';

        foreach (DB::select($mediaSql, $mediaParams) as $row) {
            $this->applyMedia($rows[$row->day], $row, $groupByProject);
        }

        $ordered = array_map(fn (array $row): array => $this->finalizeDay($row), array_values($rows));
        $items = array_slice($ordered, ($page - 1) * $perPage, $perPage);

        return new LengthAwarePaginator($items, count($ordered), $perPage, $page, [
            'path' => LengthAwarePaginator::resolveCurrentPath(),
        ]);
    }

    private function emptyDay(string $day, bool $groupByProject): array
    {
        return [
            'date' => $day,
            'customer_cost' => null,
            'provider_cost' => null,
            'totals' => [],
            'invocation_count' => 0,
            'unknown_invocations' => 0,
            'not_submitted_invocations' => 0,
            'completion_count' => 0,
            'by_api_key' => [],
            'media' => [
                'customer_cost' => null,
                'totals' => [],
                'priced_observations' => 0,
                'unknown_observations' => 0,
                'unknown_currency_observations' => 0,
                'by_api_key' => [],
            ],
            'by_project' => $groupByProject ? [] : null,
        ];
    }

    private function applyInvocation(array &$day, object $row, bool $groupByProject): void
    {
        $currency = is_string($row->currency) ? $row->currency : null;
        $amount = $row->amount === null ? null : DecimalAmount::normalize((string) $row->amount);
        if ($row->customer_amount !== null) {
            $total = DecimalAmount::add($day['customer_cost']['amount'] ?? '0', (string) $row->customer_amount);
            $day['customer_cost'] = CustomerSpend::amount($total);
        }

        if ($row->provider_amount !== null) {
            $total = DecimalAmount::add($day['provider_cost']['amount'] ?? '0', (string) $row->provider_amount);
            $day['provider_cost'] = CustomerSpend::amount($total);
        }

        $day['invocation_count'] += (int) $row->invocation_count;
        $day['unknown_invocations'] += (int) $row->unknown_invocations;
        $day['not_submitted_invocations'] += (int) $row->not_submitted_invocations;

        if ($currency !== null && $amount !== null) {
            $day['totals'][$currency] = DecimalAmount::add($day['totals'][$currency] ?? '0', $amount);
        }

        $keyId = (string) $row->api_key_id;
        $day['by_api_key'][$keyId] ??= $this->emptyKey();
        $day['by_api_key'][$keyId]['invocation_count'] += (int) $row->invocation_count;
        $day['by_api_key'][$keyId]['unknown_invocations'] += (int) $row->unknown_invocations;
        $day['by_api_key'][$keyId]['not_submitted_invocations'] += (int) $row->not_submitted_invocations;

        if ($currency !== null && $amount !== null) {
            $day['by_api_key'][$keyId]['totals'][$currency] = DecimalAmount::add($day['by_api_key'][$keyId]['totals'][$currency] ?? '0', $amount);
        }

        if ($groupByProject) {
            $projectId = (string) $row->project_id;
            $day['by_project'][$projectId] ??= $this->emptyProject();
            $day['by_project'][$projectId]['invocation_count'] += (int) $row->invocation_count;
            $day['by_project'][$projectId]['unknown_invocations'] += (int) $row->unknown_invocations;
            $day['by_project'][$projectId]['not_submitted_invocations'] += (int) $row->not_submitted_invocations;

            if ($currency !== null && $amount !== null) {
                $day['by_project'][$projectId]['totals'][$currency] = DecimalAmount::add($day['by_project'][$projectId]['totals'][$currency] ?? '0', $amount);
            }
        }
    }

    private function applyCompletion(array &$day, object $row, bool $groupByProject): void
    {
        $count = (int) $row->completions;
        $day['completion_count'] += $count;
        $keyId = (string) $row->api_key_id;
        $day['by_api_key'][$keyId] ??= $this->emptyKey();
        $day['by_api_key'][$keyId]['completion_count'] += $count;

        if ($groupByProject) {
            $projectId = (string) $row->project_id;
            $day['by_project'][$projectId] ??= $this->emptyProject();
            $day['by_project'][$projectId]['completion_count'] += $count;
        }
    }

    private function applyMedia(array &$day, object $row, bool $groupByProject): void
    {
        $currency = (string) $row->currency;
        $amount = DecimalAmount::normalize((string) $row->amount);
        $priced = (int) $row->priced_observations;
        $unknown = (int) $row->unknown_observations;
        $day['media']['priced_observations'] += $priced;
        $day['media']['unknown_observations'] += $unknown;
        $keyId = (string) $row->api_key_id;
        $day['media']['by_api_key'][$keyId] ??= $this->emptyKey();

        if ($currency === 'XXX') {
            $day['media']['unknown_currency_observations'] += $priced;
            $day['media']['by_api_key'][$keyId]['unknown_currency_observations'] += $priced;
        } else {
            $day['media']['totals'][$currency] = DecimalAmount::add($day['media']['totals'][$currency] ?? '0', $amount);
            $day['media']['by_api_key'][$keyId]['totals'][$currency] = DecimalAmount::add($day['media']['by_api_key'][$keyId]['totals'][$currency] ?? '0', $amount);
        }

        if ($groupByProject) {
            $projectId = (string) $row->project_id;
            $day['by_project'][$projectId] ??= $this->emptyProject();
            $day['by_project'][$projectId]['media']['priced_observations'] += $priced;
            $day['by_project'][$projectId]['media']['unknown_observations'] += $unknown;

            if ($currency === 'XXX') {
                $day['by_project'][$projectId]['media']['unknown_currency_observations'] += $priced;
            } else {
                $day['by_project'][$projectId]['media']['totals'][$currency] = DecimalAmount::add($day['by_project'][$projectId]['media']['totals'][$currency] ?? '0', $amount);
            }
        }
    }

    private function emptyKey(): array
    {
        return [
            'totals' => [],
            'invocation_count' => 0,
            'unknown_invocations' => 0,
            'not_submitted_invocations' => 0,
            'completion_count' => 0,
            'unknown_currency_observations' => 0,
        ];
    }

    private function emptyProject(): array
    {
        return [
            'totals' => [],
            'invocation_count' => 0,
            'unknown_invocations' => 0,
            'not_submitted_invocations' => 0,
            'completion_count' => 0,
            'media' => [
                'totals' => [],
                'priced_observations' => 0,
                'unknown_observations' => 0,
                'unknown_currency_observations' => 0,
            ],
        ];
    }

    private function finalizeDay(array $day): array
    {
        $day['totals'] = $this->money($day['totals']);
        $day['media']['totals'] = $this->money($day['media']['totals']);
        $day['by_api_key'] = $this->finalizeKeys($day['by_api_key']);
        $day['media']['by_api_key'] = $this->finalizeKeys($day['media']['by_api_key']);

        if (is_array($day['by_project'])) {
            foreach ($day['by_project'] as $projectId => $project) {
                $day['by_project'][$projectId]['project_id'] = (string) $projectId;
                $day['by_project'][$projectId]['totals'] = $this->money($project['totals']);
                $day['by_project'][$projectId]['media']['totals'] = $this->money($project['media']['totals']);
            }

            ksort($day['by_project']);
            $day['by_project'] = array_values($day['by_project']);
        }

        return $day;
    }

    private function finalizeKeys(array $keys): array
    {
        $result = [];

        foreach ($keys as $keyId => $values) {
            $values['api_key_id'] = (string) $keyId;
            $values['totals'] = $this->money($values['totals']);
            $result[] = $values;
        }

        usort($result, static fn (array $a, array $b): int => $a['api_key_id'] <=> $b['api_key_id']);

        return $result;
    }

    private function money(array $totals): array
    {
        ksort($totals);
        $result = [];

        foreach ($totals as $currency => $amount) {
            $result[] = ['currency' => (string) $currency, 'amount' => DecimalAmount::normalize($amount)];
        }

        return $result;
    }

    private function days(CarbonImmutable $from, CarbonImmutable $to): array
    {
        $days = [];

        for ($day = $from->startOfDay(); $day->lessThanOrEqualTo($to->startOfDay()); $day = $day->addDay()) {
            $days[] = $day->toDateString();
        }

        return $days;
    }
}
