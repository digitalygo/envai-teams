<?php

declare(strict_types=1);

namespace App\Policies;

use App\Enums\CompanyRole;
use App\Models\Company;
use App\Models\CompanyMembership;
use App\Models\User;
use App\Services\Tenancy\TenancyAccess;

final class CompanyMembershipPolicy
{
    public function __construct(private readonly TenancyAccess $access) {}

    public function viewAny(User $user, Company $company): bool
    {
        return $this->managesCompany($user, $company);
    }

    public function update(User $user, CompanyMembership $membership, Company $company): bool
    {
        return $membership->company_id === $company->getKey()
            && $this->managesCompany($user, $company);
    }

    public function delete(User $user, CompanyMembership $membership, Company $company): bool
    {
        return $membership->company_id === $company->getKey()
            && $this->managesCompany($user, $company);
    }

    private function managesCompany(User $user, Company $company): bool
    {
        return $this->access->isSuperAdmin($user)
            || $this->access->companyRole($user, $company) === CompanyRole::Admin;
    }
}
