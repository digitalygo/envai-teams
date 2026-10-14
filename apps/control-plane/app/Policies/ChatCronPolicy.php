<?php

declare(strict_types=1);

namespace App\Policies;

use App\Models\ChatCron;
use App\Models\User;

class ChatCronPolicy
{
    public function viewAny(User $user): bool
    {
        return true;
    }

    public function view(User $user, ChatCron $cron): bool
    {
        return $cron->user_id === $user->getKey();
    }

    public function update(User $user, ChatCron $cron): bool
    {
        return $cron->user_id === $user->getKey();
    }

    public function delete(User $user, ChatCron $cron): bool
    {
        return $cron->user_id === $user->getKey();
    }
}
