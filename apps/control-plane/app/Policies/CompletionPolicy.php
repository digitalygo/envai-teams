<?php

declare(strict_types=1);

namespace App\Policies;

use App\Auth\ProjectKeyPrincipal;
use App\Models\Completion;
use App\Models\User;
use App\Services\Tenancy\ProjectContext;

class CompletionPolicy
{
    public function __construct(private readonly ProjectContext $context) {}

    public function viewAny(User|ProjectKeyPrincipal $principal): bool
    {
        return $this->context->projectIdOrNull() !== null;
    }

    public function view(User|ProjectKeyPrincipal $principal, Completion $completion): bool
    {
        return $this->context->projectIdOrNull() === $completion->project_id;
    }
}
