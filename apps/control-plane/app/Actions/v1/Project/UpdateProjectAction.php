<?php

declare(strict_types=1);

namespace App\Actions\v1\Project;

use App\Http\Requests\v1\Project\UpdateProjectRequest;
use App\Http\Resources\v1\Project\ProjectResource;
use App\Models\Project;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

final class UpdateProjectAction
{
    use AsAction;

    public function __construct(
        private readonly TenancyAccess $access,
        private readonly AuditLogger $audit,
    ) {}

    public function handle(Collection $data, User $user, string $projectId): Project
    {
        $project = $this->access->managedProject($user, $projectId);

        return DB::transaction(function () use ($data, $user, $project): Project {
            $company = $this->access->lockedCompany((string) $project->company_id);
            $this->access->assertCompanyAdmin($user, $company);

            $locked = Project::query()
                ->where('company_id', $company->getKey())
                ->whereKey($project->getKey())
                ->lockForUpdate()
                ->first();

            if ($locked === null) {
                throw new NotFoundHttpException;
            }

            $locked->update([
                'name' => (string) $data->get('name'),
                'description' => $data->get('description'),
            ]);

            $this->audit->record(
                AuditLogger::ACTION_PROJECT_UPDATED,
                AuditLogger::RESULT_SUCCESS,
                AuditLogger::ACTOR_USER,
                (string) $user->getKey(),
                'project',
                (string) $locked->getKey(),
                (string) $company->getKey(),
                (string) $locked->getKey(),
            );

            return $locked;
        });
    }

    public function asController(UpdateProjectRequest $request, string $project): ProjectResource
    {
        $user = $request->user();
        assert($user instanceof User);

        return new ProjectResource($this->handle(collect($request->validated()), $user, $project));
    }
}
