<?php

declare(strict_types=1);

namespace App\Policies;

use App\Auth\ProjectKeyPrincipal;
use App\Models\ChatCron;
use App\Models\User;
use App\Services\Tenancy\ProjectContext;

final class ChatCronPolicy
{
    public function __construct(private readonly ProjectContext $context) {}

    public function viewAny(User|ProjectKeyPrincipal $principal): bool
    {
        return $this->context->projectIdOrNull() !== null;
    }

    public function view(User|ProjectKeyPrincipal $principal, ChatCron $cron): bool
    {
        return $this->context->projectIdOrNull() === $cron->project_id;
    }

    public function update(User|ProjectKeyPrincipal $principal, ChatCron $cron): bool
    {
        return $this->context->projectIdOrNull() === $cron->project_id;
    }

    public function delete(User|ProjectKeyPrincipal $principal, ChatCron $cron): bool
    {
        return $this->context->projectIdOrNull() === $cron->project_id;
    }
}
