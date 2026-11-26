<?php

declare(strict_types=1);

namespace App\Services\Billing;

use App\Enums\CompanyRole;
use App\Models\ApiKey;
use App\Models\Company;
use App\Models\Project;
use App\Models\ProjectMembership;
use App\Models\User;
use App\Services\Tenancy\TenancyAccess;

final class FinancialPolicy
{
    public function __construct(private readonly TenancyAccess $access) {}

    public function canViewWallet(User $user, Company $company): bool
    {
        return $this->managesCompany($user, $company);
    }

    public function assertCanManageWallet(User $user, Company $company): void
    {
        if (! $this->managesCompany($user, $company)) {
            throw new BillingException('billing_forbidden', 403);
        }
    }

    public function canViewProjectLimit(User $user, Project $project): bool
    {
        $company = $project->company;

        if ($company === null) {
            return false;
        }

        if ($this->managesCompany($user, $company)) {
            return true;
        }

        if ($this->access->companyRole($user, $company) !== CompanyRole::User) {
            return false;
        }

        return ProjectMembership::query()
            ->where('project_id', $project->getKey())
            ->where('user_id', $user->getKey())
            ->exists();
    }

    public function assertCanManageProjectLimit(User $user, Project $project): void
    {
        $company = $project->company;

        if ($company === null || ! $this->managesCompany($user, $company)) {
            throw new BillingException('billing_limit_forbidden', 403);
        }
    }

    public function canViewApiKeyLimit(User $user, ApiKey $apiKey): bool
    {
        $project = $apiKey->project;

        return $project !== null && $this->canViewProjectLimit($user, $project);
    }

    public function assertCanManageApiKeyLimit(User $user, ApiKey $apiKey): void
    {
        $project = $apiKey->project;

        if ($project === null) {
            throw new BillingException('billing_limit_forbidden', 403);
        }

        $this->assertCanManageProjectLimit($user, $project);
    }

    private function managesCompany(User $user, Company $company): bool
    {
        return $this->access->isSuperAdmin($user)
            || $this->access->companyRole($user, $company) === CompanyRole::Admin;
    }
}
