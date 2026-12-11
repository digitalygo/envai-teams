<?php

declare(strict_types=1);

namespace App\Services\ChatCron;

use Carbon\CarbonImmutable;

final class ChatCronScheduleCursor
{
    public static function nextSlot(
        ChatCronSchedule $schedule,
        ?int $repeatCount,
        CarbonImmutable $maxUntil,
        int $index,
    ): ?CarbonImmutable {
        if ($repeatCount !== null && $index >= $repeatCount) {
            return null;
        }

        $last = $schedule->lastScheduledAt();

        if ($last === null) {
            return null;
        }

        $slot = $schedule->scheduledAt($index);

        if ($slot->greaterThan($last) || $slot->greaterThan($maxUntil)) {
            return null;
        }

        return $slot;
    }
}
