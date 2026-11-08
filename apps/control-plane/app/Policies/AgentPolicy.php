<?php

declare(strict_types=1);

namespace App\Policies;

use App\Auth\ProjectKeyPrincipal;
use App\Models\AgentDefinition;
use App\Models\User;
use App\Services\Tenancy\ProjectContext;

class AgentPolicy
{
    public function __construct(private readonly ProjectContext $context) {}

    public function viewAny(User|ProjectKeyPrincipal $principal): bool
    {
        return $this->context->projectIdOrNull() !== null;
    }

    public function view(User|ProjectKeyPrincipal $principal, AgentDefinition $agent): bool
    {
        return $this->context->projectIdOrNull() === $agent->project_id;
    }

    public function create(User|ProjectKeyPrincipal $principal): bool
    {
        return $this->context->projectIdOrNull() !== null;
    }

    public function update(User|ProjectKeyPrincipal $principal, AgentDefinition $agent): bool
    {
        return $this->context->projectIdOrNull() === $agent->project_id;
    }

    public function delete(User|ProjectKeyPrincipal $principal, AgentDefinition $agent): bool
    {
        return $this->context->projectIdOrNull() === $agent->project_id;
    }
}
