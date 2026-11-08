<?php

declare(strict_types=1);

use App\Services\ChatCron\ChatCronSchedule;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\Config;

function chatCronScheduleAnchor(): CarbonImmutable
{
    return CarbonImmutable::parse('2026-01-15 10:00:00', 'UTC');
}

function chatCronScheduleInput(array $overrides = []): array
{
    return array_merge(['interval_minutes' => 60, 'repeat_count' => 3], $overrides);
}

function chatCronScheduleIso(?CarbonImmutable $moment): ?string
{
    return $moment?->utc()->format('Y-m-d\TH:i:s\Z');
}

describe('ChatCronSchedule', function (): void {
    it('accepts 43200 one-minute slots inside thirty days', function (): void {
        $anchor = chatCronScheduleAnchor();

        $schedule = ChatCronSchedule::create([
            'interval_minutes' => 1,
            'repeat_count' => 43200,
        ], $anchor, 30);

        expect(chatCronScheduleIso($schedule->lastScheduledAt()))->toBe(chatCronScheduleIso($anchor->addDays(30)));
    });

    it('rejects 43201 one-minute slots past thirty days', function (): void {
        $anchor = chatCronScheduleAnchor();

        expect(fn () => ChatCronSchedule::create([
            'interval_minutes' => 1,
            'repeat_count' => 43201,
        ], $anchor, 30))->toThrow(InvalidArgumentException::class);
    });

    it('defaults the first slot to the creation time plus one interval', function (): void {
        $anchor = chatCronScheduleAnchor();

        $schedule = ChatCronSchedule::create(['interval_minutes' => 15, 'repeat_count' => 2], $anchor, 30);

        expect(chatCronScheduleIso($schedule->firstScheduledAt()))->toBe(chatCronScheduleIso($anchor->addMinutes(15)));
        expect(chatCronScheduleIso($schedule->lastScheduledAt()))->toBe(chatCronScheduleIso($anchor->addMinutes(30)));
    });

    it('reads the duration default from the envai config', function (): void {
        Config::set('envai.crons.max_duration_days', 30);
        $anchor = chatCronScheduleAnchor();

        $schedule = ChatCronSchedule::create(['interval_minutes' => 1, 'repeat_count' => 43200], $anchor);

        expect($schedule->maxDurationDays())->toBe(30);
        expect(chatCronScheduleIso($schedule->maxUntil()))->toBe(chatCronScheduleIso($anchor->addDays(30)));
    });

    it('rejects a non positive configured duration', function (): void {
        expect(fn () => ChatCronSchedule::create(chatCronScheduleInput(), chatCronScheduleAnchor(), 0))
            ->toThrow(InvalidArgumentException::class);
    });

    it('keeps an explicit start_at inside the horizon', function (): void {
        $anchor = chatCronScheduleAnchor();
        $startAt = $anchor->addDays(29);

        $schedule = ChatCronSchedule::create([
            'interval_minutes' => 1440,
            'start_at' => $startAt->toIso8601String(),
            'repeat_count' => 1,
        ], $anchor, 30);

        expect(chatCronScheduleIso($schedule->firstScheduledAt()))->toBe(chatCronScheduleIso($startAt));
        expect(chatCronScheduleIso($schedule->lastScheduledAt()))->toBe(chatCronScheduleIso($startAt));
    });

    it('rejects a daily start whose first occurrence crosses the horizon', function (): void {
        $anchor = chatCronScheduleAnchor();

        expect(fn () => ChatCronSchedule::create([
            'daily_at' => '08:00',
            'timezone' => 'UTC',
            'start_at' => $anchor->addDays(29)->addHours(23)->toIso8601String(),
            'repeat_count' => 1,
        ], $anchor, 30))->toThrow(InvalidArgumentException::class);
    });

    it('rejects a delayed start whose count crosses the horizon', function (): void {
        $anchor = chatCronScheduleAnchor();

        expect(fn () => ChatCronSchedule::create([
            'interval_minutes' => 1440,
            'start_at' => $anchor->addDays(29)->toIso8601String(),
            'repeat_count' => 3,
        ], $anchor, 30))->toThrow(InvalidArgumentException::class);
    });

    it('rejects a start_at beyond the horizon or in the past', function (): void {
        $anchor = chatCronScheduleAnchor();

        expect(fn () => ChatCronSchedule::create([
            'interval_minutes' => 60,
            'start_at' => $anchor->addDays(31)->toIso8601String(),
            'repeat_count' => 1,
        ], $anchor, 30))->toThrow(InvalidArgumentException::class);

        expect(fn () => ChatCronSchedule::create([
            'interval_minutes' => 60,
            'start_at' => $anchor->subMinute()->toIso8601String(),
            'repeat_count' => 1,
        ], $anchor, 30))->toThrow(InvalidArgumentException::class);
    });

    it('requires an offset on explicit timestamps', function (): void {
        $anchor = chatCronScheduleAnchor();

        expect(fn () => ChatCronSchedule::create([
            'interval_minutes' => 60,
            'repeat_count' => 1,
            'start_at' => '2026-01-15T12:00:00',
        ], $anchor, 30))->toThrow(InvalidArgumentException::class);

        expect(fn () => ChatCronSchedule::create([
            'interval_minutes' => 60,
            'until' => '2026-01-15T12:00:00',
        ], $anchor, 30))->toThrow(InvalidArgumentException::class);
    });

    it('rejects a default first slot beyond the horizon', function (): void {
        $anchor = chatCronScheduleAnchor();

        expect(fn () => ChatCronSchedule::create([
            'interval_minutes' => 43201,
            'until' => $anchor->addHour()->toIso8601String(),
        ], $anchor, 30))->toThrow(InvalidArgumentException::class);
    });

    it('rejects an explicit timestamp that cannot be parsed', function (): void {
        $anchor = chatCronScheduleAnchor();

        expect(fn () => ChatCronSchedule::create([
            'interval_minutes' => 60,
            'until' => '2026-13-45T99:00:00Z',
        ], $anchor, 30))->toThrow(InvalidArgumentException::class);
    });

    it('rejects calendar overflow, malformed offsets and free text timestamps', function (string $value): void {
        $anchor = chatCronScheduleAnchor();

        expect(fn () => ChatCronSchedule::create([
            'interval_minutes' => 60,
            'until' => $value,
        ], $anchor, 30))->toThrow(InvalidArgumentException::class);
    })->with([
        'calendar overflow' => ['2026-02-30T10:00:00Z'],
        'april overflow' => ['2026-04-31T10:00:00Z'],
        'hour overflow' => ['2026-01-15T24:00:00Z'],
        'minute overflow' => ['2026-01-15T10:60:00Z'],
        'second overflow' => ['2026-01-15T10:00:60Z'],
        'offset overflow' => ['2026-01-15T10:00:00+15:00'],
        'offset minute on max hour' => ['2026-01-15T10:00:00+14:30'],
        'malformed offset' => ['2026-01-15T10:00:00+2:00'],
        'free text' => ['next monday'],
        'suffix only' => ['not a timestampZ'],
    ]);

    it('accepts fractional seconds and explicit offsets', function (): void {
        $anchor = chatCronScheduleAnchor();

        $fraction = ChatCronSchedule::create([
            'interval_minutes' => 60,
            'start_at' => '2026-01-15T10:00:00.250Z',
            'repeat_count' => 1,
        ], $anchor, 30);

        expect(chatCronScheduleIso($fraction->firstScheduledAt()))->toBe('2026-01-15T10:00:00Z');

        $offset = ChatCronSchedule::create([
            'interval_minutes' => 60,
            'start_at' => '2026-01-16T12:00:00+14:00',
            'repeat_count' => 1,
        ], $anchor, 30);

        expect(chatCronScheduleIso($offset->firstScheduledAt()))->toBe('2026-01-15T22:00:00Z');
    });

    it('rejects huge counts and intervals without arithmetic overflow', function (): void {
        $anchor = chatCronScheduleAnchor();

        expect(fn () => ChatCronSchedule::create([
            'interval_minutes' => 1,
            'repeat_count' => '999999999999999999999999999999',
        ], $anchor, 30))->toThrow(InvalidArgumentException::class);

        expect(fn () => ChatCronSchedule::create([
            'interval_minutes' => PHP_INT_MAX,
            'repeat_count' => 2,
        ], $anchor, 30))->toThrow(InvalidArgumentException::class);

        expect(fn () => ChatCronSchedule::create([
            'interval_minutes' => 43200,
            'repeat_count' => 43200,
        ], $anchor, 30))->toThrow(InvalidArgumentException::class);
    });

    it('rejects a configured duration beyond the supported range', function (): void {
        expect(fn () => ChatCronSchedule::create(chatCronScheduleInput(), chatCronScheduleAnchor(), PHP_INT_MAX))
            ->toThrow(InvalidArgumentException::class);
    });

    it('rejects a slot index beyond the supported horizon', function (): void {
        $schedule = ChatCronSchedule::create(chatCronScheduleInput(), chatCronScheduleAnchor(), 30);

        expect(fn () => $schedule->scheduledAt(43201))->toThrow(InvalidArgumentException::class);
    });

    it('returns no next slot when the cursor is beyond the supported horizon', function (): void {
        $anchor = chatCronScheduleAnchor();
        $schedule = ChatCronSchedule::create([
            'interval_minutes' => 60,
            'until' => $anchor->addDays(2)->toIso8601String(),
        ], $anchor, 30);

        expect($schedule->nextScheduledAt($anchor->addDays(36500)))->toBeNull();
    });

    it('stops at the earlier of repeat_count and until', function (): void {
        $anchor = chatCronScheduleAnchor();

        $byCount = ChatCronSchedule::create([
            'interval_minutes' => 60,
            'repeat_count' => 2,
            'until' => $anchor->addHours(10)->toIso8601String(),
        ], $anchor, 30);

        expect(chatCronScheduleIso($byCount->lastScheduledAt()))->toBe(chatCronScheduleIso($anchor->addHours(2)));

        $byUntil = ChatCronSchedule::create([
            'interval_minutes' => 60,
            'repeat_count' => 10,
            'until' => $anchor->addHours(3)->toIso8601String(),
        ], $anchor, 30);

        expect(chatCronScheduleIso($byUntil->lastScheduledAt()))->toBe(chatCronScheduleIso($anchor->addHours(3)));
    });

    it('validates the count horizon even when until stops earlier', function (): void {
        $anchor = chatCronScheduleAnchor();

        expect(fn () => ChatCronSchedule::create([
            'interval_minutes' => 1440,
            'repeat_count' => 31,
            'until' => $anchor->addDays(2)->toIso8601String(),
        ], $anchor, 30))->toThrow(InvalidArgumentException::class);
    });

    it('requires until to be in the future and inside the horizon', function (): void {
        $anchor = chatCronScheduleAnchor();

        expect(fn () => ChatCronSchedule::create([
            'interval_minutes' => 60,
            'until' => $anchor->subSecond()->toIso8601String(),
        ], $anchor, 30))->toThrow(InvalidArgumentException::class);

        expect(fn () => ChatCronSchedule::create([
            'interval_minutes' => 60,
            'until' => $anchor->addDays(31)->toIso8601String(),
        ], $anchor, 30))->toThrow(InvalidArgumentException::class);
    });

    it('requires until to be at or after the first occurrence', function (): void {
        $anchor = chatCronScheduleAnchor();

        expect(fn () => ChatCronSchedule::create([
            'interval_minutes' => 60,
            'until' => $anchor->addMinutes(30)->toIso8601String(),
        ], $anchor, 30))->toThrow(InvalidArgumentException::class);
    });

    it('walks the next due dates up to the last slot', function (): void {
        $anchor = chatCronScheduleAnchor();
        $schedule = ChatCronSchedule::create(['interval_minutes' => 30, 'repeat_count' => 3], $anchor, 30);

        expect(chatCronScheduleIso($schedule->nextScheduledAt($anchor)))->toBe(chatCronScheduleIso($anchor->addMinutes(30)));
        expect(chatCronScheduleIso($schedule->nextScheduledAt($anchor->addMinutes(30))))->toBe(chatCronScheduleIso($anchor->addMinutes(60)));
        expect(chatCronScheduleIso($schedule->nextScheduledAt($anchor->addMinutes(75))))->toBe(chatCronScheduleIso($anchor->addMinutes(90)));
        expect($schedule->nextScheduledAt($anchor->addMinutes(90)))->toBeNull();
        expect($schedule->nextScheduledAt($anchor->addMinutes(120)))->toBeNull();
    });

    it('uses until as the last slot for interval schedules', function (): void {
        $anchor = chatCronScheduleAnchor();
        $schedule = ChatCronSchedule::create([
            'interval_minutes' => 45,
            'until' => $anchor->addHours(2)->toIso8601String(),
        ], $anchor, 30);

        expect(chatCronScheduleIso($schedule->lastScheduledAt()))->toBe(chatCronScheduleIso($anchor->addMinutes(90)));
        expect(chatCronScheduleIso($schedule->nextScheduledAt($anchor)))->toBe(chatCronScheduleIso($anchor->addMinutes(45)));
        expect($schedule->nextScheduledAt($anchor->addHours(2)))->toBeNull();
    });

    it('keeps the local daily time across daylight saving changes', function (): void {
        $anchor = CarbonImmutable::parse('2026-03-06 12:00:00', 'UTC');
        $schedule = ChatCronSchedule::create([
            'daily_at' => '08:00',
            'timezone' => 'America/New_York',
            'repeat_count' => 3,
        ], $anchor, 30);

        $first = $schedule->scheduledAt(0)->setTimezone('America/New_York');
        $second = $schedule->scheduledAt(1)->setTimezone('America/New_York');
        $third = $schedule->scheduledAt(2)->setTimezone('America/New_York');

        expect($first->format('Y-m-d H:i'))->toBe('2026-03-06 08:00');
        expect($second->format('Y-m-d H:i'))->toBe('2026-03-07 08:00');
        expect($third->format('Y-m-d H:i'))->toBe('2026-03-08 08:00');
        expect($first->format('P'))->toBe('-05:00');
        expect($third->format('P'))->toBe('-04:00');
    });

    it('schedules a nonexistent local time once per calendar date', function (): void {
        $anchor = CarbonImmutable::parse('2026-03-08 05:00:00', 'UTC');
        $schedule = ChatCronSchedule::create([
            'daily_at' => '02:30',
            'timezone' => 'America/New_York',
            'repeat_count' => 2,
        ], $anchor, 30);

        $first = $schedule->scheduledAt(0)->setTimezone('America/New_York');
        $second = $schedule->scheduledAt(1)->setTimezone('America/New_York');

        expect($first->format('Y-m-d H:i'))->toBe('2026-03-08 03:30');
        expect($second->format('Y-m-d H:i'))->toBe('2026-03-09 02:30');
    });

    it('chooses the first instant for an ambiguous local time', function (): void {
        $anchor = CarbonImmutable::parse('2026-11-01 04:00:00', 'UTC');
        $schedule = ChatCronSchedule::create([
            'daily_at' => '01:30',
            'timezone' => 'America/New_York',
            'repeat_count' => 1,
        ], $anchor, 30);

        $first = $schedule->scheduledAt(0)->setTimezone('America/New_York');

        expect($first->format('Y-m-d H:i'))->toBe('2026-11-01 01:30');
        expect($first->format('P'))->toBe('-04:00');
        expect(chatCronScheduleIso($schedule->firstScheduledAt()))->toBe('2026-11-01T05:30:00Z');
    });

    it('honours start_at for daily schedules', function (): void {
        $anchor = CarbonImmutable::parse('2026-06-01 20:00:00', 'UTC');
        $schedule = ChatCronSchedule::create([
            'daily_at' => '08:00',
            'timezone' => 'America/New_York',
            'start_at' => '2026-06-02T10:00:00-04:00',
            'repeat_count' => 1,
        ], $anchor, 30);

        $first = $schedule->scheduledAt(0)->setTimezone('America/New_York');

        expect($first->format('Y-m-d H:i'))->toBe('2026-06-03 08:00');
    });

    it('computes the last daily slot before until', function (): void {
        $anchor = CarbonImmutable::parse('2026-06-01 00:00:00', 'UTC');
        $schedule = ChatCronSchedule::create([
            'daily_at' => '08:00',
            'timezone' => 'Europe/Rome',
            'until' => '2026-06-04T07:00:00+02:00',
        ], $anchor, 30);

        $last = $schedule->lastScheduledAt()->setTimezone('Europe/Rome');

        expect($last->format('Y-m-d H:i'))->toBe('2026-06-03 08:00');
    });

    it('walks the daily next slots and stops at until', function (): void {
        $anchor = CarbonImmutable::parse('2026-06-01 00:00:00', 'UTC');
        $schedule = ChatCronSchedule::create([
            'daily_at' => '08:00',
            'timezone' => 'UTC',
            'until' => '2026-06-03T08:00:00+00:00',
        ], $anchor, 30);

        expect(chatCronScheduleIso($schedule->nextScheduledAt($anchor)))->toBe('2026-06-01T08:00:00Z');
        expect(chatCronScheduleIso($schedule->nextScheduledAt(CarbonImmutable::parse('2026-06-01 08:00:00', 'UTC'))))->toBe('2026-06-02T08:00:00Z');
        expect(chatCronScheduleIso($schedule->nextScheduledAt(CarbonImmutable::parse('2026-06-02 09:00:00', 'UTC'))))->toBe('2026-06-03T08:00:00Z');
        expect($schedule->nextScheduledAt(CarbonImmutable::parse('2026-06-03 08:00:00', 'UTC')))->toBeNull();
    });

    it('accepts numeric string recursion values', function (): void {
        $schedule = ChatCronSchedule::create(['interval_minutes' => '30', 'repeat_count' => '2'], chatCronScheduleAnchor(), 30);

        expect($schedule->intervalMinutes())->toBe(30);
        expect($schedule->repeatCount())->toBe(2);
    });

    it('rejects invalid schedules', function (array $input): void {
        expect(fn () => ChatCronSchedule::create($input, chatCronScheduleAnchor(), 30))
            ->toThrow(InvalidArgumentException::class);
    })->with([
        'missing recurrence' => [['repeat_count' => 1]],
        'both recurrences' => [['interval_minutes' => 60, 'daily_at' => '08:00', 'timezone' => 'UTC', 'repeat_count' => 1]],
        'missing limit' => [['interval_minutes' => 60]],
        'zero interval' => [['interval_minutes' => 0, 'repeat_count' => 1]],
        'negative interval' => [['interval_minutes' => -5, 'repeat_count' => 1]],
        'text interval' => [['interval_minutes' => 'soon', 'repeat_count' => 1]],
        'zero repeat count' => [['interval_minutes' => 60, 'repeat_count' => 0]],
        'daily without timezone' => [['daily_at' => '08:00', 'repeat_count' => 1]],
        'invalid daily hour' => [['daily_at' => '24:00', 'timezone' => 'UTC', 'repeat_count' => 1]],
        'invalid timezone' => [['daily_at' => '08:00', 'timezone' => 'Mars/Olympus', 'repeat_count' => 1]],
    ]);

    it('rejects a negative slot index', function (): void {
        $schedule = ChatCronSchedule::create(chatCronScheduleInput(), chatCronScheduleAnchor(), 30);

        expect(fn () => $schedule->scheduledAt(-1))->toThrow(InvalidArgumentException::class);
    });

    it('exposes cron attributes with the immutable settings snapshot', function (): void {
        $anchor = chatCronScheduleAnchor();
        $schedule = ChatCronSchedule::create([
            'interval_minutes' => 90,
            'start_at' => $anchor->addMinutes(5)->toIso8601String(),
            'repeat_count' => 4,
        ], $anchor, 30);

        $attributes = $schedule->cronAttributes();

        expect($attributes['interval_minutes'])->toBe(90);
        expect($attributes['daily_at'])->toBeNull();
        expect($attributes['repeat_count'])->toBe(4);
        expect(chatCronScheduleIso($attributes['next_due_at']))->toBe(chatCronScheduleIso($anchor->addMinutes(5)));
        expect(chatCronScheduleIso($attributes['max_until']))->toBe(chatCronScheduleIso($anchor->addDays(30)));
        expect($attributes['status'])->toBe('active');

        $snapshot = $schedule->snapshot();

        expect($snapshot['interval_minutes'])->toBe(90);
        expect($snapshot['daily_at'])->toBeNull();
        expect($snapshot['timezone'])->toBeNull();
        expect($snapshot['start_at'])->toBe($anchor->addMinutes(5)->toIso8601String());
    });

    it('exposes the remaining accessors', function (): void {
        $anchor = chatCronScheduleAnchor();
        $schedule = ChatCronSchedule::create(chatCronScheduleInput(), $anchor, 30);

        expect($schedule->createdAt()->toIso8601String())->toBe($anchor->toIso8601String());
        expect($schedule->intervalMinutes())->toBe(60);
        expect($schedule->dailyAt())->toBeNull();
        expect($schedule->timezone())->toBeNull();
        expect($schedule->startAt())->toBeNull();
        expect($schedule->repeatCount())->toBe(3);
        expect($schedule->until())->toBeNull();
        expect($schedule->maxDurationDays())->toBe(30);
    });
});
