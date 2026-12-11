<?php

declare(strict_types=1);

namespace App\Policies;

use App\Auth\ProjectKeyPrincipal;
use App\Models\User;

class LlmModelPolicy
{
    public function viewAny(User|ProjectKeyPrincipal $principal): bool
    {
        return true;
    }
}
