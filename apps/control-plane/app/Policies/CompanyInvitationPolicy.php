<?php

declare(strict_types=1);

namespace App\Policies;

use App\Enums\CompanyRole;
use App\Models\Company;
use App\Models\CompanyInvitation;
use App\Models\User;
use App\Services\Tenancy\TenancyAccess;

final class CompanyInvitationPolicy
{
    public function __construct(private readonly TenancyAccess $access) {}

    public function viewAny(User $user, Company $company): bool
    {
        return $this->managesCompany($user, $company);
    }

    public function create(User $user, Company $company): bool
    {
        return $this->managesCompany($user, $company);
    }

    public function delete(User $user, CompanyInvitation $invitation, Company $company): bool
    {
        return $invitation->company_id === $company->getKey()
            && $this->managesCompany($user, $company);
    }

    public function resend(User $user, CompanyInvitation $invitation, Company $company): bool
    {
        return $invitation->company_id === $company->getKey()
            && $this->managesCompany($user, $company);
    }

    private function managesCompany(User $user, Company $company): bool
    {
        return $this->access->isSuperAdmin($user)
            || $this->access->companyRole($user, $company) === CompanyRole::Admin;
    }
}
