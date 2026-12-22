<?php

declare(strict_types=1);

namespace App\Services\ModelCatalog;

use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;

final class ModelTeamAvailabilityStatistics
{
    private const int WINDOW_DAYS = 30;

    /**
     * @return array<string, array{percentage: float, successful_calls: int, measured_calls: int, window_days: int}>
     */
    public function forProject(string $projectId): array
    {
        $now = CarbonImmutable::now('UTC');
        $until = $now->toISOString();

        // An HTTP 5xx proves the request failed even when the recorder marks the billing outcome unknown.
        // For success also require the provider response ID and token counts: a truncated stream may have a response ID
        // but usually will not include the final usage report. Untyped transport errors cannot be distinguished from cancellation.
        $rows = DB::select(<<<'SQL'
            WITH classified_calls AS (
                SELECT requested_model,
                    CASE
                        WHEN status = 'completed' AND error_code IS NULL
                             AND NULLIF(BTRIM(provider_request_id), '') IS NOT NULL
                             AND jsonb_typeof(usage->'input_tokens') = 'number'
                             AND usage->>'input_tokens' ~ '^(0|[1-9][0-9]*)$'
                             AND jsonb_typeof(usage->'output_tokens') = 'number'
                             AND usage->>'output_tokens' ~ '^(0|[1-9][0-9]*)$'
                            THEN TRUE
                        WHEN status IN ('failed', 'outcome_unknown') AND error_code ~ '^http_5[0-9]{2}$'
                            THEN FALSE
                        WHEN status = 'failed' AND error_code IN ('http_429', 'invalid_response')
                            THEN FALSE
                    END AS succeeded
                FROM ai_invocations
                WHERE project_id = ? AND provider = 'openrouter'
                    AND started_at >= ? AND started_at < ?
                    AND finished_at >= started_at AND finished_at <= ?
            )
            SELECT requested_model, COUNT(*) AS measured_calls,
                COUNT(*) FILTER (WHERE succeeded) AS successful_calls
            FROM classified_calls
            WHERE succeeded IS NOT NULL
            GROUP BY requested_model
            SQL, [$projectId, $now->subDays(self::WINDOW_DAYS)->toISOString(), $until, $until]);

        $statistics = [];

        foreach ($rows as $row) {
            $measured = (int) $row->measured_calls;
            $successful = (int) $row->successful_calls;
            $statistics[$row->requested_model] = [
                'percentage' => 100.0 * $successful / $measured,
                'successful_calls' => $successful,
                'measured_calls' => $measured,
                'window_days' => self::WINDOW_DAYS,
            ];
        }

        return $statistics;
    }
}
