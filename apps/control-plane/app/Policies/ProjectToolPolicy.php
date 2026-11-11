<?php

declare(strict_types=1);

namespace App\Policies;

use App\Auth\ProjectKeyPrincipal;
use App\Models\ProjectTool;
use App\Models\User;
use App\Services\Tenancy\ProjectContext;

class ProjectToolPolicy
{
    public function __construct(private readonly ProjectContext $context) {}

    public function viewAny(User|ProjectKeyPrincipal $principal): bool
    {
        return $this->context->projectIdOrNull() !== null;
    }

    public function view(User|ProjectKeyPrincipal $principal, ProjectTool $tool): bool
    {
        return $this->context->projectIdOrNull() === $tool->project_id;
    }

    public function create(User|ProjectKeyPrincipal $principal): bool
    {
        return $this->context->projectIdOrNull() !== null;
    }

    public function update(User|ProjectKeyPrincipal $principal, ProjectTool $tool): bool
    {
        return $this->context->projectIdOrNull() === $tool->project_id;
    }

    public function delete(User|ProjectKeyPrincipal $principal, ProjectTool $tool): bool
    {
        return $this->context->projectIdOrNull() === $tool->project_id;
    }
}
