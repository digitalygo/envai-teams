<?php

declare(strict_types=1);

namespace App\Actions\v1\Project;

use App\Http\Requests\v1\Project\StoreProjectRequest;
use App\Http\Resources\v1\Project\ProjectResource;
use App\Models\Project;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;

final class StoreProjectAction
{
    use AsAction;

    public function __construct(
        private readonly TenancyAccess $access,
        private readonly AuditLogger $audit,
    ) {}

    public function handle(Collection $data, User $user, string $companyId): Project
    {
        $company = $this->access->visibleCompany($user, $companyId);
        $this->access->assertCompanyAdmin($user, $company);

        return DB::transaction(function () use ($data, $user, $companyId): Project {
            $company = $this->access->lockedCompany($companyId);
            $this->access->assertCompanyAdmin($user, $company);

            $project = Project::query()->forceCreate([
                'company_id' => $company->getKey(),
                'name' => (string) $data->get('name'),
                'description' => $data->get('description'),
            ]);

            $this->audit->record(
                AuditLogger::ACTION_PROJECT_CREATED,
                AuditLogger::RESULT_SUCCESS,
                AuditLogger::ACTOR_USER,
                (string) $user->getKey(),
                'project',
                (string) $project->getKey(),
                (string) $company->getKey(),
                (string) $project->getKey(),
            );

            return $project;
        });
    }

    public function asController(StoreProjectRequest $request, string $company): JsonResponse
    {
        $user = $request->user();
        assert($user instanceof User);

        return (new ProjectResource($this->handle(collect($request->validated()), $user, $company)))
            ->response()
            ->setStatusCode(201);
    }
}
