<?php

declare(strict_types=1);

namespace App\Policies;

use App\Enums\CompanyRole;
use App\Models\Company;
use App\Models\User;
use App\Services\Tenancy\TenancyAccess;

final class CompanyPolicy
{
    public function __construct(private readonly TenancyAccess $access) {}

    public function viewAny(User $user): bool
    {
        return $user->exists;
    }

    public function view(User $user, Company $company): bool
    {
        return $this->access->isSuperAdmin($user)
            || $this->access->companyRole($user, $company) !== null;
    }

    public function create(User $user): bool
    {
        return $user->exists;
    }

    public function update(User $user, Company $company): bool
    {
        return $this->manage($user, $company);
    }

    public function delete(User $user, Company $company): bool
    {
        return $this->manage($user, $company);
    }

    public function manage(User $user, Company $company): bool
    {
        return $this->access->isSuperAdmin($user)
            || $this->access->companyRole($user, $company) === CompanyRole::Admin;
    }
}
