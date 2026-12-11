<?php

declare(strict_types=1);

namespace App\Actions\v1\ProjectMember;

use App\Http\Requests\v1\ProjectMember\UpdateProjectMemberRequest;
use App\Http\Resources\v1\ProjectMember\ProjectMemberResource;
use App\Models\CompanyMembership;
use App\Models\Project;
use App\Models\ProjectMembership;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

final class UpdateProjectMemberAction
{
    use AsAction;

    public function __construct(
        private readonly TenancyAccess $access,
        private readonly AuditLogger $audit,
    ) {}

    public function handle(User $user, string $projectId, string $userId): ProjectMembership
    {
        $project = $this->access->managedProject($user, $projectId);
        $this->access->companyMember($user, $project->company, $userId);

        $membership = DB::transaction(function () use ($user, $project, $userId): ProjectMembership {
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

            $companyMember = CompanyMembership::query()
                ->where('company_id', $company->getKey())
                ->where('user_id', $userId)
                ->lockForUpdate()
                ->first();

            if ($companyMember === null) {
                throw new NotFoundHttpException;
            }

            $assignment = ProjectMembership::query()
                ->where('project_id', $lockedProject->getKey())
                ->where('user_id', $userId)
                ->first();
            $alreadyAssigned = $assignment !== null;

            if ($assignment === null) {
                $assignment = ProjectMembership::query()->forceCreate([
                    'company_id' => $company->getKey(),
                    'project_id' => $lockedProject->getKey(),
                    'user_id' => $userId,
                ]);
            }

            $this->audit->record(
                AuditLogger::ACTION_PROJECT_MEMBER_ASSIGNED,
                AuditLogger::RESULT_SUCCESS,
                AuditLogger::ACTOR_USER,
                (string) $user->getKey(),
                'project_membership',
                (string) $assignment->getKey(),
                (string) $company->getKey(),
                (string) $lockedProject->getKey(),
                metadata: ['already_assigned' => $alreadyAssigned],
            );

            return $assignment;
        });

        $membership->load('user');

        return $membership;
    }

    public function asController(UpdateProjectMemberRequest $request, string $project, string $user): JsonResponse
    {
        $actor = $request->user();
        assert($actor instanceof User);

        return (new ProjectMemberResource($this->handle($actor, $project, $user)))
            ->response()
            ->setStatusCode(200);
    }
}
