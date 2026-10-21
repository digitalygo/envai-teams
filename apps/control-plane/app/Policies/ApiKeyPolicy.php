<?php

declare(strict_types=1);

namespace App\Policies;

use App\Auth\ProjectKeyPrincipal;
use App\Models\ApiKey;
use App\Models\User;
use App\Services\Tenancy\ProjectContext;

class ApiKeyPolicy
{
    public function __construct(private readonly ProjectContext $context) {}

    public function viewAny(User|ProjectKeyPrincipal $principal): bool
    {
        return $principal instanceof User && $this->context->projectIdOrNull() !== null;
    }

    public function view(User|ProjectKeyPrincipal $principal, ApiKey $apiKey): bool
    {
        return $principal instanceof User && $this->context->projectIdOrNull() === $apiKey->project_id;
    }

    public function create(User|ProjectKeyPrincipal $principal): bool
    {
        return $principal instanceof User && $this->context->projectIdOrNull() !== null;
    }

    public function delete(User|ProjectKeyPrincipal $principal, ApiKey $apiKey): bool
    {
        return $principal instanceof User && $this->context->projectIdOrNull() === $apiKey->project_id;
    }
}
