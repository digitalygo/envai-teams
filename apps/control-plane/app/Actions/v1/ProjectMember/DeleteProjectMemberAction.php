<?php

declare(strict_types=1);

namespace App\Actions\v1\ProjectMember;

use App\Http\Requests\v1\ProjectMember\DeleteProjectMemberRequest;
use App\Models\Project;
use App\Models\ProjectMembership;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Http\Response;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

final class DeleteProjectMemberAction
{
    use AsAction;

    public function __construct(
        private readonly TenancyAccess $access,
        private readonly AuditLogger $audit,
    ) {}

    public function handle(User $user, string $projectId, string $userId): void
    {
        $project = $this->access->managedProject($user, $projectId);

        DB::transaction(function () use ($user, $project, $userId): void {
            $company = $this->access->lockedCompany((string) $project->company_id);
            $this->access->assertCompanyAdmin($user, $company);

            $lockedProject = Project::query()
                ->where('company_id', $company->getKey())
                ->whereKey($project->getKey())
                ->lockForUpdate()
                ->first();

            if ($lockedProject === null) {
                throw new NotFoundHttpException;
            }

            $assignment = ProjectMembership::query()
                ->where('project_id', $lockedProject->getKey())
                ->where('user_id', $userId)
                ->lockForUpdate()
                ->first();

            if ($assignment === null) {
                throw new NotFoundHttpException;
            }

            $assignmentId = (string) $assignment->getKey();
            $assignment->delete();

            $this->audit->record(
                AuditLogger::ACTION_PROJECT_MEMBER_REMOVED,
                AuditLogger::RESULT_SUCCESS,
                AuditLogger::ACTOR_USER,
                (string) $user->getKey(),
                'project_membership',
                $assignmentId,
                (string) $company->getKey(),
                (string) $lockedProject->getKey(),
            );
        });
    }

    public function asController(DeleteProjectMemberRequest $request, string $project, string $user): Response
    {
        $actor = $request->user();
        assert($actor instanceof User);

        $this->handle($actor, $project, $user);

        return response()->noContent();
    }
}
