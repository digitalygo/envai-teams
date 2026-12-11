<?php

declare(strict_types=1);

use App\Services\Billing\Data\ResetSchedule;
use App\Services\Billing\SpendPeriodCalculator;
use Carbon\CarbonImmutable;

it('computes hour, day, and week boundaries from the anchor', function (): void {
    $calculator = new SpendPeriodCalculator;
    $anchor = new DateTimeImmutable('2026-01-01 00:00:00', new DateTimeZone('UTC'));

    [$hourStart, $hourEnd] = $calculator->bounds(new ResetSchedule('hour', 6, $anchor, 'UTC'), CarbonImmutable::parse('2026-01-01 13:30:00', 'UTC'));
    [$dayStart, $dayEnd] = $calculator->bounds(new ResetSchedule('day', 2, $anchor, 'UTC'), CarbonImmutable::parse('2026-01-05 13:30:00', 'UTC'));
    [$weekStart, $weekEnd] = $calculator->bounds(new ResetSchedule('week', 1, $anchor, 'UTC'), CarbonImmutable::parse('2026-01-15 13:30:00', 'UTC'));

    expect($hourStart->toIso8601String())->toBe('2026-01-01T12:00:00+00:00')
        ->and($hourEnd->toIso8601String())->toBe('2026-01-01T18:00:00+00:00')
        ->and($dayStart->toIso8601String())->toBe('2026-01-05T00:00:00+00:00')
        ->and($dayEnd->toIso8601String())->toBe('2026-01-07T00:00:00+00:00')
        ->and($weekStart->toIso8601String())->toBe('2026-01-15T00:00:00+00:00')
        ->and($weekEnd->toIso8601String())->toBe('2026-01-22T00:00:00+00:00');
});

it('clamps month-end boundaries without overflow', function (): void {
    $calculator = new SpendPeriodCalculator;
    $schedule = new ResetSchedule(
        'month',
        1,
        new DateTimeImmutable('2026-01-31 00:00:00', new DateTimeZone('UTC')),
        'Europe/Rome',
    );

    [$start, $end] = $calculator->bounds($schedule, CarbonImmutable::parse('2026-03-15 12:00:00', 'UTC'));

    expect($start->toIso8601String())->toBe('2026-02-28T00:00:00+00:00')
        ->and($end->toIso8601String())->toBe('2026-03-30T23:00:00+00:00');
});

it('keeps daily boundaries aligned across the spring DST transition', function (): void {
    $calculator = new SpendPeriodCalculator;
    $schedule = new ResetSchedule(
        'day',
        1,
        new DateTimeImmutable('2026-03-28 01:30:00', new DateTimeZone('UTC')),
        'Europe/Rome',
    );

    [$start, $end] = $calculator->bounds($schedule, CarbonImmutable::parse('2026-03-29 12:00:00', 'UTC'));

    expect($start->toIso8601String())->toBe('2026-03-29T01:30:00+00:00')
        ->and($end->toIso8601String())->toBe('2026-03-30T00:30:00+00:00')
        ->and((float) (($end->getTimestamp() - $start->getTimestamp()) / 3600))->toBe(23.0);
});

it('keeps daily boundaries aligned across the autumn DST transition', function (): void {
    $calculator = new SpendPeriodCalculator;
    $schedule = new ResetSchedule(
        'day',
        1,
        new DateTimeImmutable('2026-10-24 01:30:00', new DateTimeZone('UTC')),
        'Europe/Rome',
    );

    [$start, $end] = $calculator->bounds($schedule, CarbonImmutable::parse('2026-10-24 12:00:00', 'UTC'));

    expect($start->toIso8601String())->toBe('2026-10-24T01:30:00+00:00')
        ->and($end->toIso8601String())->toBe('2026-10-25T02:30:00+00:00')
        ->and((float) (($end->getTimestamp() - $start->getTimestamp()) / 3600))->toBe(25.0);
});

it('returns the next boundary strictly after the reference instant', function (): void {
    $calculator = new SpendPeriodCalculator;
    $schedule = new ResetSchedule(
        'day',
        1,
        new DateTimeImmutable('2026-01-01 00:00:00', new DateTimeZone('UTC')),
        'UTC',
    );

    expect($calculator->nextBoundary($schedule, CarbonImmutable::parse('2026-01-10 00:00:00', 'UTC'))->toIso8601String())
        ->toBe('2026-01-11T00:00:00+00:00');
});
