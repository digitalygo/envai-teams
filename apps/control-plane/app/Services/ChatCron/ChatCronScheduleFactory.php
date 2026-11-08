<?php

declare(strict_types=1);

namespace App\Services\ChatCron;

use App\Models\ChatCron;
use Carbon\CarbonImmutable;
use RuntimeException;

final class ChatCronScheduleFactory
{
    public static function fromCron(ChatCron $cron): ChatCronSchedule
    {
        $createdAt = CarbonImmutable::instance($cron->created_at)->utc();
        $maxUntil = CarbonImmutable::instance($cron->max_until)->utc();
        $days = self::durationDays($createdAt, $maxUntil);

        return ChatCronSchedule::create([
            'interval_minutes' => $cron->interval_minutes,
            'daily_at' => $cron->daily_at,
            'timezone' => $cron->timezone,
            'start_at' => $cron->start_at?->toIso8601String(),
            'repeat_count' => $cron->repeat_count,
            'until' => $cron->until?->toIso8601String(),
        ], $createdAt, $days);
    }

    public static function durationDays(CarbonImmutable $createdAt, CarbonImmutable $maxUntil): int
    {
        $seconds = (int) $createdAt->diffInSeconds($maxUntil, true);
        $days = intdiv($seconds, 86400);

        if ($days < 1 || $days * 86400 !== $seconds || ! $createdAt->addDays($days)->equalTo($maxUntil)) {
            throw new RuntimeException('The cron max_until does not match the configured maximum duration.');
        }

        return $days;
    }
}
