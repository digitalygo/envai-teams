<?php

declare(strict_types=1);

namespace App\Policies;

use App\Models\AgentDefinition;
use App\Models\User;

class AgentPolicy
{
    public function viewAny(User $user): bool
    {
        return true;
    }

    public function view(User $user, AgentDefinition $agent): bool
    {
        return $agent->user_id === $user->getKey();
    }

    public function create(User $user): bool
    {
        return true;
    }

    public function update(User $user, AgentDefinition $agent): bool
    {
        return $agent->user_id === $user->getKey();
    }

    public function delete(User $user, AgentDefinition $agent): bool
    {
        return $agent->user_id === $user->getKey();
    }
}
