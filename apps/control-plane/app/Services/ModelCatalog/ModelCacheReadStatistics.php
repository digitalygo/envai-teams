<?php

declare(strict_types=1);

namespace App\Services\ModelCatalog;

use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;

final class ModelCacheReadStatistics
{
    private const int WINDOW_DAYS = 30;

    /**
     * @return array<string, array{percentage: float, measured_calls: int, window_days: int}>
     */
    public function forProject(string $projectId): array
    {
        $now = CarbonImmutable::now('UTC');

        // OpenRouter Chat Completions counts cached reads within prompt_tokens.
        // Include only responses with both counters, so an omitted cache counter is never treated as a miss.
        $rows = DB::select(<<<'SQL'
            WITH measured_calls AS (
                SELECT requested_model,
                    CASE WHEN jsonb_typeof(usage->'input_tokens') = 'number'
                              AND usage->>'input_tokens' ~ '^(0|[1-9][0-9]{0,15})$'
                         THEN (usage->>'input_tokens')::numeric END AS input_tokens,
                    CASE WHEN jsonb_typeof(usage->'cached_read_tokens') = 'number'
                              AND usage->>'cached_read_tokens' ~ '^(0|[1-9][0-9]{0,15})$'
                         THEN (usage->>'cached_read_tokens')::numeric END AS cached_read_tokens
                FROM ai_invocations
                WHERE project_id = ? AND provider = 'openrouter' AND status = 'completed'
                    AND started_at >= ? AND started_at < ?
            )
            SELECT requested_model, COUNT(*) AS measured_calls,
                100 * SUM(cached_read_tokens) / SUM(input_tokens) AS percentage
            FROM measured_calls
            WHERE input_tokens > 0 AND cached_read_tokens <= input_tokens
            GROUP BY requested_model
            SQL, [$projectId, $now->subDays(self::WINDOW_DAYS)->toISOString(), $now->toISOString()]);

        $statistics = [];

        foreach ($rows as $row) {
            $statistics[$row->requested_model] = [
                'percentage' => (float) $row->percentage,
                'measured_calls' => (int) $row->measured_calls,
                'window_days' => self::WINDOW_DAYS,
            ];
        }

        return $statistics;
    }
}
