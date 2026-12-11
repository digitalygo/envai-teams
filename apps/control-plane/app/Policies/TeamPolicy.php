<?php

declare(strict_types=1);

namespace App\Policies;

use App\Auth\ProjectKeyPrincipal;
use App\Models\Team;
use App\Models\User;
use App\Services\Tenancy\ProjectContext;

class TeamPolicy
{
    public function __construct(private readonly ProjectContext $context) {}

    public function viewAny(User|ProjectKeyPrincipal $principal): bool
    {
        return $this->context->projectIdOrNull() !== null;
    }

    public function view(User|ProjectKeyPrincipal $principal, Team $team): bool
    {
        return $this->context->projectIdOrNull() === $team->project_id;
    }

    public function create(User|ProjectKeyPrincipal $principal): bool
    {
        return $this->context->projectIdOrNull() !== null;
    }

    public function update(User|ProjectKeyPrincipal $principal, Team $team): bool
    {
        return $this->context->projectIdOrNull() === $team->project_id;
    }

    public function delete(User|ProjectKeyPrincipal $principal, Team $team): bool
    {
        return $this->context->projectIdOrNull() === $team->project_id;
    }
}
