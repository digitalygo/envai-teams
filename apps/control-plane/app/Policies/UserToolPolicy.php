<?php

declare(strict_types=1);

namespace App\Policies;

use App\Models\User;
use App\Models\UserTool;

class UserToolPolicy
{
    public function viewAny(User $user): bool
    {
        return true;
    }

    public function view(User $user, UserTool $tool): bool
    {
        return $tool->user_id === $user->getKey();
    }

    public function create(User $user): bool
    {
        return true;
    }

    public function update(User $user, UserTool $tool): bool
    {
        return $tool->user_id === $user->getKey();
    }

    public function delete(User $user, UserTool $tool): bool
    {
        return $tool->user_id === $user->getKey();
    }
}
