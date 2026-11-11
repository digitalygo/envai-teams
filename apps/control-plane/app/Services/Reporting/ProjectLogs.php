<?php

declare(strict_types=1);

namespace App\Services\Reporting;

use App\Models\Project;
use Carbon\CarbonImmutable;
use Illuminate\Pagination\LengthAwarePaginator;
use Illuminate\Support\Facades\DB;
use stdClass;

final class ProjectLogs
{
    public function __construct(private readonly TraceMetadata $metadata) {}

    public function paginate(
        Project $project,
        CarbonImmutable $from,
        CarbonImmutable $to,
        ?string $chatId,
        array $apiKeyIds,
        array $workspaceIds,
        array $types,
        int $page,
        int $perPage,
    ): LengthAwarePaginator {
        $query = DB::table('chat_events')
            ->where('project_id', $project->getKey())
            ->where('ts', '>=', $from->startOfDay()->utc()->toDateTimeString())
            ->where('ts', '<', $to->addDay()->startOfDay()->utc()->toDateTimeString())
            ->orderByDesc('ts')
            ->orderByDesc('id');

        if ($chatId !== null) {
            $query->where('chat_id', $chatId);
        }

        if ($apiKeyIds !== []) {
            $query->where(function ($scoped) use ($apiKeyIds): void {
                $scoped->whereIn('api_key_id', $apiKeyIds)->orWhereIn('actor_api_key_id', $apiKeyIds);
            });
        }

        if ($workspaceIds !== []) {
            $query->whereIn('workspace_id', $workspaceIds);
        }

        if ($types !== []) {
            $query->whereIn('type', $types);
        }

        $paginator = $query->paginate($perPage, [
            'id', 'project_id', 'api_key_id', 'actor_api_key_id', 'chat_id', 'workspace_id',
            'seq', 'turn_id', 'type', 'ts', 'agent', 'data',
        ], 'page', $page);

        $paginator->setCollection(
            $paginator->getCollection()->map(fn (stdClass $row): array => $this->present($row)),
        );

        return $paginator;
    }

    private function present(stdClass $row): array
    {
        return [
            'id' => $row->id,
            'project_id' => $row->project_id,
            'api_key_id' => $row->api_key_id,
            'actor_api_key_id' => $row->actor_api_key_id,
            'chat_id' => $row->chat_id,
            'workspace_id' => $row->workspace_id,
            'seq' => (int) $row->seq,
            'turn_id' => $row->turn_id,
            'type' => $row->type,
            'ts' => $row->ts,
            'agent' => $this->metadata->sanitizeAgent($this->metadata->decode($row->agent)),
            'data' => $this->metadata->sanitizeData($this->metadata->decode($row->data)),
        ];
    }
}
