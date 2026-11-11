<?php

declare(strict_types=1);

namespace App\Services\Tenancy;

use App\Enums\CompanyRole;
use App\Models\AgentDefinition;
use App\Models\ApiKey;
use App\Models\Company;
use App\Models\CompanyMembership;
use App\Models\Project;
use App\Models\ProjectTool;
use App\Models\Team;
use App\Models\User;
use App\Models\Workspace;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Database\Eloquent\ModelNotFoundException;
use Illuminate\Database\Eloquent\Relations\HasMany;
use Symfony\Component\HttpKernel\Exception\AccessDeniedHttpException;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

final class TenancyAccess
{
    public function isSuperAdmin(User $user): bool
    {
        return $user->is_super_admin === true;
    }

    public function companyRole(User $user, Company $company): ?CompanyRole
    {
        $role = CompanyMembership::query()
            ->where('company_id', $company->getKey())
            ->where('user_id', $user->getKey())
            ->value('role');

        if ($role instanceof CompanyRole) {
            return $role;
        }

        return $role === null ? null : CompanyRole::from($role);
    }

    public function visibleCompany(User $user, string $companyId): Company
    {
        $query = Company::query()
            ->whereKey($companyId)
            ->whereNull('companies.deleted_at');

        if (! $this->isSuperAdmin($user)) {
            $userId = $user->getKey();
            $query
                ->whereHas('memberships', static fn (Builder $memberships): Builder => $memberships
                    ->where('user_id', $userId))
                ->with(['memberships' => static fn (HasMany $memberships): HasMany => $memberships
                    ->where('user_id', $userId)]);
        }

        $company = $query->first();

        if ($company === null) {
            throw new NotFoundHttpException;
        }

        return $company;
    }

    public function managedCompany(User $user, string $companyId): Company
    {
        $company = $this->visibleCompany($user, $companyId);

        if (! $this->isSuperAdmin($user) && $this->companyRole($user, $company) !== CompanyRole::Admin) {
            throw new AccessDeniedHttpException;
        }

        return $company;
    }

    public function companyProjects(User $user, Company $company): Builder
    {
        $query = Project::query()->where('company_id', $company->getKey());

        if ($this->isSuperAdmin($user) || $this->companyRole($user, $company) === CompanyRole::Admin) {
            return $query;
        }

        return $query->whereHas('memberships', static fn (Builder $memberships): Builder => $memberships
            ->where('user_id', $user->getKey()));
    }

    public function visibleProject(User $user, string $projectId): Project
    {
        $project = $this->accessibleProjects($user)->with('company')->whereKey($projectId)->first();

        if ($project === null || $project->company === null) {
            throw new NotFoundHttpException;
        }

        return $project;
    }

    public function visibleWorkspace(User $user, string $workspaceId): Workspace
    {
        $workspace = Workspace::query()
            ->whereKey($workspaceId)
            ->whereIn('project_id', $this->accessibleProjects($user)->select('id'))
            ->whereHas('project')
            ->first();

        if ($workspace === null) {
            throw new NotFoundHttpException;
        }

        return $workspace;
    }

    public function projectWorkspace(Project $project, string $workspaceId): Workspace
    {
        $workspace = Workspace::query()
            ->whereKey($workspaceId)
            ->where('project_id', $project->getKey())
            ->first();

        if ($workspace === null) {
            throw new NotFoundHttpException;
        }

        return $workspace;
    }

    public function visibleAgent(User $user, string $agentId): AgentDefinition
    {
        $agent = AgentDefinition::query()
            ->whereKey($agentId)
            ->whereIn('project_id', $this->accessibleProjects($user)->select('id'))
            ->first();

        if ($agent === null) {
            throw new NotFoundHttpException;
        }

        return $agent;
    }

    public function visibleTeam(User $user, string $teamId): Team
    {
        $team = Team::query()
            ->whereKey($teamId)
            ->whereIn('project_id', $this->accessibleProjects($user)->select('id'))
            ->first();

        if ($team === null) {
            throw new NotFoundHttpException;
        }

        return $team;
    }

    public function visibleProjectTool(User $user, string $name): ProjectTool
    {
        $tool = ProjectTool::query()
            ->where('name', $name)
            ->whereIn('project_id', $this->accessibleProjects($user)->select('id'))
            ->first();

        if ($tool === null) {
            throw new NotFoundHttpException;
        }

        return $tool;
    }

    public function visibleApiKey(User $user, string $apiKeyId): ApiKey
    {
        $apiKey = ApiKey::query()
            ->whereKey($apiKeyId)
            ->whereIn('project_id', $this->accessibleProjects($user)->select('id'))
            ->first();

        if ($apiKey === null) {
            throw new NotFoundHttpException;
        }

        return $apiKey;
    }

    private function accessibleProjects(User $user): Builder
    {
        $query = Project::query()
            ->whereNull('projects.deleted_at')
            ->whereHas('company', static fn (Builder $companies): Builder => $companies
                ->whereNull('companies.deleted_at'));

        if ($this->isSuperAdmin($user)) {
            return $query;
        }

        $userId = $user->getKey();

        return $query->where(static function (Builder $projects) use ($userId): void {
            $projects->whereHas('company.memberships', static fn (Builder $memberships): Builder => $memberships
                ->where('user_id', $userId)
                ->where('role', CompanyRole::Admin->value))
                ->orWhere(static function (Builder $assignedProjects) use ($userId): void {
                    $assignedProjects
                        ->whereHas('company.memberships', static fn (Builder $memberships): Builder => $memberships
                            ->where('user_id', $userId)
                            ->where('role', CompanyRole::User->value))
                        ->whereHas('memberships', static fn (Builder $memberships): Builder => $memberships
                            ->where('user_id', $userId));
                });
        });
    }

    public function managedProject(User $user, string $projectId): Project
    {
        $project = $this->visibleProject($user, $projectId);

        if (! $this->isSuperAdmin($user) && $this->companyRole($user, $project->company) !== CompanyRole::Admin) {
            throw new AccessDeniedHttpException;
        }

        return $project;
    }

    public function companyMember(User $user, Company $company, string $userId): CompanyMembership
    {
        $membership = CompanyMembership::query()
            ->where('company_id', $company->getKey())
            ->where('user_id', $userId)
            ->first();

        if ($membership === null) {
            throw new NotFoundHttpException;
        }

        return $membership;
    }

    public function lockedCompany(string $companyId): Company
    {
        try {
            return Company::query()->whereKey($companyId)->lockForUpdate()->firstOrFail();
        } catch (ModelNotFoundException) {
            throw new NotFoundHttpException;
        }
    }

    public function assertCompanyAdmin(User $user, Company $company): void
    {
        if (! $this->isSuperAdmin($user) && $this->companyRole($user, $company) !== CompanyRole::Admin) {
            throw new AccessDeniedHttpException;
        }
    }
}
