<?php

declare(strict_types=1);

namespace App\Services\ModelCatalog;

use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;

final class ModelServingProviders
{
    /** @return array<string, list<string>> */
    public function forProject(string $projectId): array
    {
        $now = CarbonImmutable::now('UTC');
        $rows = DB::select(<<<'SQL'
            SELECT requested_model, metadata->>'serving_provider' AS name
            FROM ai_invocations
            WHERE project_id = ? AND provider = 'openrouter'
                AND status = 'completed' AND NULLIF(provider_request_id, '') IS NOT NULL
                AND finished_at >= ? AND finished_at < ?
                AND jsonb_typeof(metadata->'serving_provider') = 'string'
                AND metadata->>'serving_provider' ~ '^[A-Za-z0-9][A-Za-z0-9 .&''()_-]{0,79}$'
            GROUP BY requested_model, name
            ORDER BY requested_model, MAX(finished_at) DESC, name
            SQL, [$projectId, $now->subDays(30)->toISOString(), $now->toISOString()]);

        $providers = [];
        foreach ($rows as $row) {
            $folded = strtolower(str_replace([' ', '-', '_', '.'], '', $row->name));
            if (str_contains($folded, 'openrouter')) {
                continue;
            }

            $list = $providers[$row->requested_model] ?? [];
            if (count($list) < 16 && ! in_array(strtolower($row->name), array_map(strtolower(...), $list), true)) {
                $providers[$row->requested_model][] = $row->name;
            }
        }

        return $providers;
    }
}
