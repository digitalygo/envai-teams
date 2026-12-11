<?php

declare(strict_types=1);

namespace App\Actions\v1\Project;

use App\Http\Requests\v1\Project\DeleteProjectRequest;
use App\Http\Resources\v1\Cleanup\CleanupResource;
use App\Jobs\ProcessContentCleanup;
use App\Models\Project;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use App\Services\Cleanup\ContentCleanupService;
use App\Services\Cleanup\ContentCutService;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;

final class DeleteProjectAction
{
    use AsAction;

    public function __construct(
        private readonly ContentCutService $cut,
        private readonly ContentCleanupService $cleanup,
        private readonly AuditLogger $audit,
    ) {}

    public function handle(User $user, string $projectId): array
    {
        return DB::transaction(function () use ($user, $projectId): array {
            $companyId = (string) Project::query()->whereKey($projectId)->value('company_id');
            $intents = $this->cut->deleteProject($user, $projectId);

            $this->audit->record(
                AuditLogger::ACTION_PROJECT_DELETED,
                AuditLogger::RESULT_SUCCESS,
                AuditLogger::ACTOR_USER,
                (string) $user->getKey(),
                'project',
                $projectId,
                $companyId === '' ? null : $companyId,
                $projectId,
            );

            DB::afterCommit(static fn () => ProcessContentCleanup::dispatch());

            return $intents;
        });
    }

    public function asController(DeleteProjectRequest $request, string $project): CleanupResource
    {
        $user = $request->user();
        assert($user instanceof User);

        $intents = $this->handle($user, $project);

        return new CleanupResource([
            'resource_type' => 'project',
            'resource_id' => $project,
            'cleanup' => $this->cleanup->describe($intents),
        ]);
    }
}
