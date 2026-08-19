<?php

declare(strict_types=1);

namespace App\Policies;

use App\Models\Completion;
use App\Models\User;

class CompletionPolicy
{
    public function viewAny(User $user): bool
    {
        return true;
    }

    public function view(User $user, Completion $completion): bool
    {
        return $completion->user_id === $user->getKey();
    }
}
