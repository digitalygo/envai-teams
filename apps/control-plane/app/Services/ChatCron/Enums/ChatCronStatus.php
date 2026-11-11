<?php

declare(strict_types=1);

namespace App\Services\ChatCron\Enums;

enum ChatCronStatus: string
{
    case Active = 'active';
    case Completed = 'completed';
    case Cancelled = 'cancelled';

    public function isActive(): bool
    {
        return $this === self::Active;
    }
}
