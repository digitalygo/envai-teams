<?php

declare(strict_types=1);

namespace App\Policies;

use App\Enums\CompanyRole;
use App\Models\Company;
use App\Models\CompanyMembership;
use App\Models\Project;
use App\Models\ProjectMembership;
use App\Models\User;
use App\Services\Tenancy\TenancyAccess;

final class ProjectPolicy
{
    public function __construct(private readonly TenancyAccess $access) {}

    public function viewAny(User $user, Company $company): bool
    {
        return $this->access->isSuperAdmin($user)
            || $this->access->companyRole($user, $company) !== null;
    }

    public function create(User $user, Company $company): bool
    {
        return $this->managesCompany($user, $company);
    }

    public function view(User $user, Project $project): bool
    {
        if ($this->access->isSuperAdmin($user)) {
            return true;
        }

        $company = $project->company;

        if ($company === null) {
            return false;
        }

        $role = $this->access->companyRole($user, $company);

        return $role === CompanyRole::Admin
            || ($role === CompanyRole::User && ProjectMembership::query()
                ->where('project_id', $project->getKey())
                ->where('user_id', $user->getKey())
                ->exists());
    }

    public function update(User $user, Project $project): bool
    {
        return $this->managesProjectCompany($user, $project);
    }

    public function delete(User $user, Project $project): bool
    {
        return $this->managesProjectCompany($user, $project);
    }

    public function viewMembers(User $user, Project $project): bool
    {
        return $this->managesProjectCompany($user, $project);
    }

    public function assignMember(User $user, Project $project, CompanyMembership $membership): bool
    {
        return $project->company_id === $membership->company_id
            && $this->managesProjectCompany($user, $project);
    }

    public function removeMember(User $user, Project $project, ProjectMembership $membership): bool
    {
        return $project->getKey() === $membership->project_id
            && $project->company_id === $membership->company_id
            && $this->managesProjectCompany($user, $project);
    }

    private function managesProjectCompany(User $user, Project $project): bool
    {
        $company = $project->company;

        return $company !== null && $this->managesCompany($user, $company);
    }

    private function managesCompany(User $user, Company $company): bool
    {
        return $this->access->isSuperAdmin($user)
            || $this->access->companyRole($user, $company) === CompanyRole::Admin;
    }
}
