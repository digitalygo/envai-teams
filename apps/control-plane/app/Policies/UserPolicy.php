<?php

declare(strict_types=1);

namespace App\Policies;

use App\Models\User;
use App\Services\Tenancy\TenancyAccess;

final class UserPolicy
{
    public function __construct(private readonly TenancyAccess $access) {}

    public function viewAny(User $user): bool
    {
        return $this->access->isSuperAdmin($user);
    }

    public function view(User $user, User $target): bool
    {
        return $this->access->isSuperAdmin($user) && $target->exists;
    }

    public function updatePlatformRole(User $user, User $target): bool
    {
        return $this->access->isSuperAdmin($user) && $target->exists;
    }

    public function acceptInvitation(User $user, User $recipient): bool
    {
        return $user->is($recipient);
    }
}
