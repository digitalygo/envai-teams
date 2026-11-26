<?php

declare(strict_types=1);

namespace App\Policies;

use App\Auth\ProjectKeyPrincipal;
use App\Models\User;
use App\Models\Workspace;
use App\Services\Tenancy\ProjectContext;

class WorkspacePolicy
{
    public function __construct(private readonly ProjectContext $context) {}

    public function viewAny(User|ProjectKeyPrincipal $principal): bool
    {
        return $this->context->projectIdOrNull() !== null;
    }

    public function view(User|ProjectKeyPrincipal $principal, Workspace $workspace): bool
    {
        return $this->context->projectIdOrNull() === $workspace->project_id;
    }

    public function create(User|ProjectKeyPrincipal $principal): bool
    {
        return $this->context->projectIdOrNull() !== null;
    }

    public function update(User|ProjectKeyPrincipal $principal, Workspace $workspace): bool
    {
        return $this->context->projectIdOrNull() === $workspace->project_id;
    }

    public function delete(User|ProjectKeyPrincipal $principal, Workspace $workspace): bool
    {
        return $this->context->projectIdOrNull() === $workspace->project_id;
    }
}
