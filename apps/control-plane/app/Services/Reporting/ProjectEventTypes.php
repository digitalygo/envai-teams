<?php

declare(strict_types=1);

namespace App\Services\Reporting;

use App\Models\Project;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;
use Illuminate\Validation\ValidationException;

final class ProjectEventTypes
{
    private const int MAX_TYPES = 1000;

    public function list(Project $project, CarbonImmutable $from, CarbonImmutable $to): array
    {
        $types = DB::transaction(function () use ($project, $from, $to): array {
            DB::statement("SET LOCAL statement_timeout = '10000ms'");

            return DB::table('chat_events')
                ->select('type')
                ->where('project_id', $project->getKey())
                ->where('ts', '>=', $from->startOfDay()->utc()->toDateTimeString())
                ->where('ts', '<', $to->addDay()->startOfDay()->utc()->toDateTimeString())
                ->distinct()
                ->orderBy('type')
                ->limit(self::MAX_TYPES + 1)
                ->pluck('type')
                ->all();
        });

        if (count($types) > self::MAX_TYPES) {
            throw ValidationException::withMessages([
                'types' => ['The event type catalog exceeds the maximum of 1000 types for the requested window.'],
            ]);
        }

        foreach ($types as $type) {
            if (! is_string($type) || trim($type) === '' || mb_strlen($type, 'UTF-8') > 80) {
                throw ValidationException::withMessages([
                    'types' => ['The event type catalog contains an event type that cannot be filtered.'],
                ]);
            }
        }

        return ['types' => array_values($types)];
    }
}
