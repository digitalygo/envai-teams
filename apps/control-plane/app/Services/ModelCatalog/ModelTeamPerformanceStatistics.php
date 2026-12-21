<?php

declare(strict_types=1);

namespace App\Services\ModelCatalog;

use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;

final class ModelTeamPerformanceStatistics
{
    private const int WINDOW_DAYS = 30;

    /**
     * @return array<string, array{window_days: int, measured_turns: int, duration_p50_ms: float, duration_p95_ms: float}>
     */
    public function forProject(string $projectId): array
    {
        $now = CarbonImmutable::now('UTC');
        $cutoff = $now->toISOString();

        // Completion timing spans the Teams turn, including orchestration and tools.
        // Its token counters span models and tool loops, so they cannot measure provider throughput.
        $rows = DB::select(<<<'SQL'
            SELECT c.model_orchestrator, COUNT(*) AS measured_turns,
                percentile_cont(0.50) WITHIN GROUP (ORDER BY c.duration_ms::double precision) AS duration_p50_ms,
                percentile_cont(0.95) WITHIN GROUP (ORDER BY c.duration_ms::double precision) AS duration_p95_ms
            FROM completions c
            JOIN execution_turn_journal j
              ON j.turn_id = c.id AND j.project_id = c.project_id
              AND j.api_key_id = c.api_key_id AND j.workspace_id = c.workspace_id
              AND j.chat_id = c.chat_id AND j.team_id = c.team_id
            WHERE c.project_id = ? AND c.status = 'succeeded'
                AND j.execution_kind = 'turn' AND j.status = 'completed'
                AND c.model_orchestrator <> ''
                AND c.started_at >= ? AND c.started_at < ?
                AND c.finished_at > c.started_at AND c.finished_at <= ?
                AND c.duration_ms BETWEEN 1 AND 9007199254740991
            GROUP BY c.model_orchestrator
            SQL, [$projectId, $now->subDays(self::WINDOW_DAYS)->toISOString(), $cutoff, $cutoff]);

        $statistics = [];

        foreach ($rows as $row) {
            $statistics[$row->model_orchestrator] = [
                'window_days' => self::WINDOW_DAYS,
                'measured_turns' => (int) $row->measured_turns,
                'duration_p50_ms' => (float) $row->duration_p50_ms,
                'duration_p95_ms' => (float) $row->duration_p95_ms,
            ];
        }

        return $statistics;
    }
}
