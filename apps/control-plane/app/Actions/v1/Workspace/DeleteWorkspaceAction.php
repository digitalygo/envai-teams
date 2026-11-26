<?php

declare(strict_types=1);

namespace App\Actions\v1\Workspace;

use App\Http\Requests\v1\Workspace\DeleteWorkspaceRequest;
use App\Http\Resources\v1\Cleanup\CleanupResource;
use App\Jobs\ProcessContentCleanup;
use App\Models\Project;
use App\Models\Workspace;
use App\Services\Audit\AuditLogger;
use App\Services\Cleanup\ContentCleanupService;
use App\Services\Cleanup\ContentCutService;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;

final class DeleteWorkspaceAction
{
    use AsAction;

    public function __construct(
        private readonly ContentCutService $cut,
        private readonly ContentCleanupService $cleanup,
        private readonly AuditLogger $audit,
    ) {}

    public function handle(Workspace $workspace, ProjectContext $context): array
    {
        return DB::transaction(function () use ($workspace, $context): array {
            $projectId = (string) $workspace->project_id;
            $workspaceId = (string) $workspace->getKey();
            $companyId = (string) Project::query()->whereKey($projectId)->value('company_id');
            $intents = $this->cut->deleteWorkspace($projectId, $workspaceId);

            $this->audit->record(
                AuditLogger::ACTION_WORKSPACE_DELETED,
                AuditLogger::RESULT_SUCCESS,
                $context->isProjectKey() ? AuditLogger::ACTOR_API_KEY : AuditLogger::ACTOR_USER,
                $context->isProjectKey() ? $context->requireApiKeyId() : $context->actorUserId(),
                'workspace',
                $workspaceId,
                $companyId === '' ? null : $companyId,
                $projectId,
            );

            DB::afterCommit(static fn () => ProcessContentCleanup::dispatch());

            return $intents;
        });
    }

    public function asController(DeleteWorkspaceRequest $request, Workspace $workspace, ProjectContext $context): CleanupResource
    {
        $intents = $this->handle($workspace, $context);

        return new CleanupResource([
            'resource_type' => 'workspace',
            'resource_id' => $workspace->getKey(),
            'cleanup' => $this->cleanup->describe($intents),
        ]);
    }
}
