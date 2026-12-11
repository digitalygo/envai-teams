<?php

declare(strict_types=1);

namespace App\Services\ChatCron\Enums;

enum ChatCronOccurrenceStatus: string
{
    case Pending = 'pending';
    case Dispatching = 'dispatching';
    case Admitted = 'admitted';
    case Delivered = 'delivered';
    case Failed = 'failed';
    case Cancelled = 'cancelled';

    public function isTerminal(): bool
    {
        return match ($this) {
            self::Delivered, self::Failed, self::Cancelled => true,
            self::Pending, self::Dispatching, self::Admitted => false,
        };
    }

    public static function nonTerminalValues(): array
    {
        return array_values(array_map(
            static fn (self $status): string => $status->value,
            array_filter(self::cases(), static fn (self $status): bool => ! $status->isTerminal()),
        ));
    }
}
