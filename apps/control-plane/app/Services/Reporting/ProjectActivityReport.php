<?php

declare(strict_types=1);

namespace App\Services\Reporting;

use App\Models\Project;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;
use OverflowException;
use stdClass;

final class ProjectActivityReport
{
    private const int MAX_SAFE_NUMBER = 9007199254740991;

    private const array BUCKETS = [0, 100, 500, 1000, 2000, 5000, 10000, 30000];

    private const array READ_TOOLS = ['read', 'wiki_read', 'skill_read', 'wiki_read_source', 'wiki_read_artifact'];

    public function aggregate(Project $project, CarbonImmutable $from, CarbonImmutable $to, ?string $chatId, ?string $apiKeyId): array
    {
        $scope = 'project_id = ? AND ts >= ?::timestamptz AND ts < ?::timestamptz';
        $bindings = [$project->getKey(), $from->startOfDay()->utc()->toIso8601String(), $to->addDay()->startOfDay()->utc()->toIso8601String()];

        if ($chatId !== null) {
            $scope .= ' AND chat_id = ?';
            $bindings[] = $chatId;
        }

        if ($apiKeyId !== null) {
            $scope .= ' AND (api_key_id = ? OR actor_api_key_id = ?)';
            $bindings[] = $apiKeyId;
            $bindings[] = $apiKeyId;
        }

        $row = DB::transaction(function () use ($scope, $bindings): stdClass {
            DB::statement("SET LOCAL statement_timeout = '10000ms'");

            return DB::selectOne($this->sql($scope), $bindings);
        });
        $summary = $this->decode($row->summary);
        $report = [
            'window' => ['from' => $from->toDateString(), 'to' => $to->toDateString(), 'timezone' => 'UTC', 'api_key_id' => $apiKeyId, 'chat_id' => $chatId],
            'coverage' => [
                'source' => 'retained_chat_events',
                'aggregation' => 'all_retained_matching_rows',
                'execution_history_complete' => false,
                'configured_retention_days' => max(1, (int) config('envai.chats.event_retention_days', 30)),
                'observed_event_count' => $summary['event_count'],
                'oldest_observed_at' => $this->timestamp($summary['oldest_at']),
                'newest_observed_at' => $this->timestamp($summary['newest_at']),
            ],
            'daily' => $this->days($from, $to, $this->decode($row->daily)),
            'event_types' => $this->decode($row->event_types),
            'tools' => $this->decode($row->tools),
            'failures' => $this->decode($row->failures),
            'durations' => $this->durations($this->decode($row->duration_stats), $this->decode($row->duration_buckets)),
            'file_reads' => $this->reads($this->decode($row->file_reads)),
        ];
        $this->assertSafeNumbers($report);

        return $report;
    }

    private function sql(string $scope): string
    {
        return <<<SQL
            WITH scoped AS (
                SELECT ts, type, (ts AT TIME ZONE 'UTC')::date::text AS date,
                    CASE WHEN jsonb_typeof(data->'tool_name') = 'string' AND length(data->>'tool_name') BETWEEN 1 AND 128 THEN data->>'tool_name' END AS tool_name,
                    CASE WHEN jsonb_typeof(data->'kind') = 'string' AND length(data->>'kind') BETWEEN 1 AND 80 THEN data->>'kind' END AS kind,
                    data->'is_error' AS is_error,
                    data->'status' AS status,
                    data#>'{usage,duration_ms}' AS duration_json
                FROM chat_events WHERE {$scope}
            ), classified AS (
                SELECT *,
                    type IN ('agent.tool.start', 'agent.tool.request') AS tool_open,
                    type IN ('agent.tool.start', 'agent.tool.request') AND kind = 'knowledge'
                        AND tool_name IN ('read', 'wiki_read', 'skill_read', 'wiki_read_source', 'wiki_read_artifact', 'wiki_read_source_pii', 'wiki_read_artifact_pii') AS read_open,
                    type = 'turn.failed' AS turn_failure,
                    type = 'agent.done' AND status = '"failed"'::jsonb AS agent_failure,
                    type IN ('agent.tool.complete', 'agent.tool.result') AND is_error = 'true'::jsonb AS tool_failure,
                    type IN ('agent.tool.complete', 'agent.tool.result') AND (is_error IS NULL OR jsonb_typeof(is_error) <> 'boolean') AS tool_unknown,
                    CASE WHEN type = 'agent.tool.complete' THEN 'tool_execution'
                        WHEN type IN ('turn.completed', 'turn.failed', 'turn.cancelled') THEN 'turn_execution' END AS duration_kind,
                    CASE WHEN duration_json IS NULL OR duration_json = 'null'::jsonb THEN 'missing'
                        WHEN jsonb_typeof(duration_json) = 'number' THEN
                            CASE WHEN duration_json::text::numeric BETWEEN 0 AND 9007199254740991 THEN 'valid' ELSE 'invalid' END
                        ELSE 'invalid' END AS duration_state
                FROM scoped
            ), measured AS MATERIALIZED (
                SELECT *, CASE WHEN duration_state = 'valid' THEN duration_json::text::numeric END AS duration_ms
                FROM classified
            ), event_groups AS (
                SELECT type, count(*) AS count, row_number() OVER (ORDER BY count(*) DESC, type COLLATE "C") AS rank
                FROM measured GROUP BY type
            ), tool_groups AS (
                SELECT tool_name, kind, count(*) AS count,
                    row_number() OVER (ORDER BY count(*) DESC, tool_name COLLATE "C", kind COLLATE "C" NULLS FIRST) AS rank
                FROM measured WHERE tool_open AND tool_name IS NOT NULL GROUP BY tool_name, kind
            ), duration_groups AS (
                SELECT duration_kind, count(*) AS candidate_count,
                    count(*) FILTER (WHERE duration_state = 'valid') AS sample_count,
                    count(*) FILTER (WHERE duration_state = 'missing') AS missing_count,
                    count(*) FILTER (WHERE duration_state = 'invalid') AS invalid_count,
                    count(*) FILTER (WHERE duration_ms = 0) AS zero_count,
                    min(duration_ms) AS min_ms, max(duration_ms) AS max_ms, avg(duration_ms) AS avg_ms,
                    percentile_cont(0.5) WITHIN GROUP (ORDER BY duration_ms::double precision) FILTER (WHERE duration_ms IS NOT NULL) AS p50_ms,
                    percentile_cont(0.95) WITHIN GROUP (ORDER BY duration_ms::double precision) FILTER (WHERE duration_ms IS NOT NULL) AS p95_ms
                FROM measured WHERE duration_kind IS NOT NULL GROUP BY duration_kind
            )
            SELECT
                (SELECT jsonb_build_object('event_count', count(*), 'oldest_at', min(ts), 'newest_at', max(ts)) FROM measured) AS summary,
                (SELECT coalesce(jsonb_agg(to_jsonb(d) ORDER BY date), '[]'::jsonb) FROM (
                    SELECT date, count(*) AS event_count, count(*) FILTER (WHERE tool_open) AS tool_start_count,
                        count(*) FILTER (WHERE read_open) AS file_read_start_count,
                        count(*) FILTER (WHERE turn_failure) AS turn_failure_count,
                        count(*) FILTER (WHERE agent_failure) AS agent_failure_count,
                        count(*) FILTER (WHERE tool_failure) AS tool_failure_count
                    FROM measured GROUP BY date
                ) d) AS daily,
                (SELECT jsonb_build_object(
                    'items', coalesce(jsonb_agg(jsonb_build_object('type', type, 'count', count) ORDER BY rank) FILTER (WHERE rank <= 50), '[]'::jsonb),
                    'other_count', coalesce(sum(count) FILTER (WHERE rank > 50), 0),
                    'omitted_group_count', count(*) FILTER (WHERE rank > 50)
                ) FROM event_groups) AS event_types,
                (SELECT jsonb_build_object(
                    'items', coalesce(jsonb_agg(jsonb_build_object('tool_name', tool_name, 'kind', kind, 'count', count) ORDER BY rank) FILTER (WHERE rank <= 50), '[]'::jsonb),
                    'other_count', coalesce(sum(count) FILTER (WHERE rank > 50), 0),
                    'omitted_group_count', count(*) FILTER (WHERE rank > 50),
                    'missing_name_count', (SELECT count(*) FROM measured WHERE tool_open AND tool_name IS NULL)
                ) FROM tool_groups) AS tools,
                (SELECT jsonb_build_object(
                    'turn_event_count', count(*) FILTER (WHERE turn_failure),
                    'agent_event_count', count(*) FILTER (WHERE agent_failure),
                    'tool_event_count', count(*) FILTER (WHERE tool_failure),
                    'tool_result_unknown_status_count', count(*) FILTER (WHERE tool_unknown)
                ) FROM measured) AS failures,
                (SELECT coalesce(jsonb_agg(to_jsonb(g)), '[]'::jsonb) FROM duration_groups g) AS duration_stats,
                (SELECT coalesce(jsonb_agg(to_jsonb(b)), '[]'::jsonb) FROM (
                    SELECT duration_kind,
                        CASE WHEN duration_ms < 100 THEN 0 WHEN duration_ms < 500 THEN 1
                            WHEN duration_ms < 1000 THEN 2 WHEN duration_ms < 2000 THEN 3
                            WHEN duration_ms < 5000 THEN 4 WHEN duration_ms < 10000 THEN 5
                            WHEN duration_ms < 30000 THEN 6 ELSE 7 END AS bucket,
                        count(*) AS count
                    FROM measured WHERE duration_kind IS NOT NULL AND duration_ms IS NOT NULL GROUP BY duration_kind, bucket
                ) b) AS duration_buckets,
                (SELECT coalesce(jsonb_agg(to_jsonb(r)), '[]'::jsonb) FROM (
                    SELECT CASE tool_name WHEN 'wiki_read_source_pii' THEN 'wiki_read_source' WHEN 'wiki_read_artifact_pii' THEN 'wiki_read_artifact' ELSE tool_name END AS tool_name, count(*) AS count FROM measured WHERE read_open GROUP BY 1
                ) r) AS file_reads
            SQL;
    }

    private function decode(mixed $value): array
    {
        return is_array($value) ? $value : json_decode((string) $value, true, 64, JSON_THROW_ON_ERROR);
    }

    private function timestamp(?string $value): ?string
    {
        return $value === null ? null : CarbonImmutable::parse($value)->utc()->toIso8601String();
    }

    private function days(CarbonImmutable $from, CarbonImmutable $to, array $observed): array
    {
        $indexed = array_column($observed, null, 'date');
        $days = [];

        for ($day = $from; $day->lessThanOrEqualTo($to); $day = $day->addDay()) {
            $date = $day->toDateString();
            $days[] = $indexed[$date] ?? [
                'date' => $date, 'event_count' => 0, 'tool_start_count' => 0, 'file_read_start_count' => 0,
                'turn_failure_count' => 0, 'agent_failure_count' => 0, 'tool_failure_count' => 0,
            ];
        }

        return $days;
    }

    private function durations(array $statistics, array $histograms): array
    {
        $indexed = array_column($statistics, null, 'duration_kind');
        $result = [];

        foreach (['tool_execution', 'turn_execution'] as $kind) {
            $distribution = $indexed[$kind] ?? [
                'candidate_count' => 0, 'sample_count' => 0, 'missing_count' => 0, 'invalid_count' => 0, 'zero_count' => 0,
                'min_ms' => null, 'max_ms' => null, 'avg_ms' => null, 'p50_ms' => null, 'p95_ms' => null,
            ];
            unset($distribution['duration_kind']);
            $buckets = [];

            foreach (self::BUCKETS as $index => $lower) {
                $buckets[$index] = ['lower_ms' => $lower, 'upper_ms' => self::BUCKETS[$index + 1] ?? null, 'count' => 0];
            }

            foreach ($histograms as $histogram) {
                if ($histogram['duration_kind'] === $kind) {
                    $buckets[$histogram['bucket']]['count'] = $histogram['count'];
                }
            }

            $distribution['buckets'] = $buckets;
            $result[$kind] = $distribution;
        }

        return $result;
    }

    private function reads(array $groups): array
    {
        $indexed = array_column($groups, 'count', 'tool_name');

        return array_map(fn (string $name): array => ['tool_name' => $name, 'count' => $indexed[$name] ?? 0], self::READ_TOOLS);
    }

    private function assertSafeNumbers(array $values): void
    {
        foreach ($values as $value) {
            if (is_array($value)) {
                $this->assertSafeNumbers($value);
            } elseif ((is_int($value) || is_float($value)) && (! is_finite((float) $value) || $value < 0 || $value > self::MAX_SAFE_NUMBER)) {
                throw new OverflowException('The activity aggregate exceeds the supported numeric range.');
            }
        }
    }
}
