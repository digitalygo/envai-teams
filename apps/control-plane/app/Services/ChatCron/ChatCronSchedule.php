<?php

declare(strict_types=1);

namespace App\Services\ChatCron;

use App\Services\ChatCron\Enums\ChatCronStatus;
use Carbon\CarbonImmutable;
use DateTimeZone;
use InvalidArgumentException;
use Throwable;

final readonly class ChatCronSchedule
{
    private const int MAX_DURATION_DAYS = 36500;

    private function __construct(
        private CarbonImmutable $createdAt,
        private CarbonImmutable $maxUntil,
        private int $maxDurationDays,
        private ?int $intervalMinutes,
        private ?string $dailyAt,
        private ?string $timezone,
        private ?CarbonImmutable $startAt,
        private ?int $repeatCount,
        private ?CarbonImmutable $until,
    ) {}

    public static function create(array $input, CarbonImmutable $createdAt, ?int $maxDurationDays = null): self
    {
        $durationDays = $maxDurationDays ?? (int) config('envai.crons.max_duration_days');

        if ($durationDays < 1 || $durationDays > self::MAX_DURATION_DAYS) {
            throw new InvalidArgumentException('The maximum cron duration must be between one and '.self::MAX_DURATION_DAYS.' days.');
        }

        $createdAt = $createdAt->utc();
        $maxUntil = $createdAt->addDays($durationDays);
        $maxSlots = $durationDays * 1440;

        [$intervalMinutes, $dailyAt, $timezone] = self::recurrence($input);

        if ($intervalMinutes !== null && $intervalMinutes > $maxSlots) {
            throw new InvalidArgumentException('interval_minutes exceeds the maximum scheduling horizon.');
        }

        $startAt = self::timestamp($input['start_at'] ?? null, 'start_at')?->utc();

        if ($startAt !== null && $startAt->lessThan($createdAt)) {
            throw new InvalidArgumentException('start_at must not be before the schedule creation time.');
        }

        if ($startAt !== null && $startAt->greaterThan($maxUntil)) {
            throw new InvalidArgumentException('start_at exceeds the maximum scheduling horizon.');
        }

        $repeatCount = self::positiveInteger($input['repeat_count'] ?? null, 'repeat_count');

        if ($repeatCount !== null && $repeatCount > $maxSlots) {
            throw new InvalidArgumentException('repeat_count exceeds the maximum scheduling horizon.');
        }

        $until = self::timestamp($input['until'] ?? null, 'until')?->utc();

        if ($until !== null && $until->lessThanOrEqualTo($createdAt)) {
            throw new InvalidArgumentException('until must be in the future.');
        }

        if ($until !== null && $until->greaterThan($maxUntil)) {
            throw new InvalidArgumentException('until exceeds the maximum scheduling horizon.');
        }

        if ($repeatCount === null && $until === null) {
            throw new InvalidArgumentException('Provide repeat_count, until, or both.');
        }

        $schedule = new self(
            $createdAt,
            $maxUntil,
            $durationDays,
            $intervalMinutes,
            $dailyAt,
            $timezone,
            $startAt,
            $repeatCount,
            $until,
        );

        if ($schedule->firstScheduledAt()->greaterThan($maxUntil)) {
            throw new InvalidArgumentException('The first occurrence exceeds the maximum scheduling horizon.');
        }

        if ($until !== null && $until->lessThan($schedule->firstScheduledAt())) {
            throw new InvalidArgumentException('until must not precede the first occurrence.');
        }

        if ($repeatCount !== null && $schedule->scheduledAt($repeatCount - 1)->greaterThan($maxUntil)) {
            throw new InvalidArgumentException('repeat_count schedules past the maximum scheduling horizon.');
        }

        return $schedule;
    }

    public function createdAt(): CarbonImmutable
    {
        return $this->createdAt;
    }

    public function maxUntil(): CarbonImmutable
    {
        return $this->maxUntil;
    }

    public function maxDurationDays(): int
    {
        return $this->maxDurationDays;
    }

    public function intervalMinutes(): ?int
    {
        return $this->intervalMinutes;
    }

    public function dailyAt(): ?string
    {
        return $this->dailyAt;
    }

    public function timezone(): ?string
    {
        return $this->timezone;
    }

    public function startAt(): ?CarbonImmutable
    {
        return $this->startAt;
    }

    public function repeatCount(): ?int
    {
        return $this->repeatCount;
    }

    public function until(): ?CarbonImmutable
    {
        return $this->until;
    }

    public function firstScheduledAt(): CarbonImmutable
    {
        if ($this->intervalMinutes !== null) {
            return ($this->startAt ?? $this->createdAt->addMinutes($this->intervalMinutes))->utc();
        }

        $timezone = $this->timezoneObject();
        $origin = ($this->startAt ?? $this->createdAt)->setTimezone($timezone);

        return $this->dailyOccurrenceAtOrAfter($origin, $timezone)->utc();
    }

    public function scheduledAt(int $index): CarbonImmutable
    {
        if ($index < 0 || $index > $this->maxSlots()) {
            throw new InvalidArgumentException('The scheduled slot index is outside the supported horizon.');
        }

        if ($this->intervalMinutes !== null) {
            return $this->firstScheduledAt()->addMinutes($index * $this->intervalMinutes);
        }

        $timezone = $this->timezoneObject();
        $date = $this->firstScheduledAt()->setTimezone($timezone)->startOfDay()->addDays($index);

        return $this->atDailyTime($date, $timezone)->utc();
    }

    public function lastScheduledAt(): ?CarbonImmutable
    {
        $last = $this->repeatCount !== null ? $this->scheduledAt($this->repeatCount - 1) : null;

        if ($this->until !== null) {
            $untilLast = $this->scheduledAtOrBefore($this->until);

            if ($last === null || $untilLast->lessThan($last)) {
                $last = $untilLast;
            }
        }

        return $last;
    }

    public function nextScheduledAt(CarbonImmutable $after): ?CarbonImmutable
    {
        $candidate = $this->scheduledAfter($after);
        $last = $this->lastScheduledAt();

        if ($candidate === null || ($last !== null && $candidate->greaterThan($last))) {
            return null;
        }

        return $candidate;
    }

    public function cronAttributes(): array
    {
        return [
            'interval_minutes' => $this->intervalMinutes,
            'daily_at' => $this->dailyAt,
            'timezone' => $this->timezone,
            'start_at' => $this->startAt,
            'repeat_count' => $this->repeatCount,
            'until' => $this->until,
            'max_until' => $this->maxUntil,
            'next_due_at' => $this->firstScheduledAt(),
            'status' => ChatCronStatus::Active->value,
        ];
    }

    public function snapshot(): array
    {
        return [
            'interval_minutes' => $this->intervalMinutes,
            'daily_at' => $this->dailyAt,
            'timezone' => $this->timezone,
            'start_at' => $this->startAt?->toIso8601String(),
        ];
    }

    private static function recurrence(array $input): array
    {
        $interval = $input['interval_minutes'] ?? null;
        $dailyAt = $input['daily_at'] ?? null;
        $timezone = $input['timezone'] ?? null;

        $hasInterval = $interval !== null && $interval !== '';
        $hasDaily = $dailyAt !== null && $dailyAt !== '';

        if ($hasInterval === $hasDaily) {
            throw new InvalidArgumentException('Provide exactly one of interval_minutes or daily_at.');
        }

        if ($hasInterval) {
            return [self::positiveInteger($interval, 'interval_minutes'), null, null];
        }

        if (! is_string($dailyAt) || preg_match('/^(?:[01][0-9]|2[0-3]):[0-5][0-9]$/', $dailyAt) !== 1) {
            throw new InvalidArgumentException('daily_at must use the HH:MM format.');
        }

        if (! is_string($timezone) || ! in_array($timezone, timezone_identifiers_list(), true)) {
            throw new InvalidArgumentException('timezone must be a valid IANA timezone identifier.');
        }

        return [null, $dailyAt, $timezone];
    }

    private static function positiveInteger(mixed $value, string $field): ?int
    {
        if ($value === null || $value === '') {
            return null;
        }

        $integer = match (true) {
            is_int($value) => $value,
            is_string($value) && ctype_digit($value) => (int) $value,
            default => throw new InvalidArgumentException($field.' must be a positive integer.'),
        };

        if ($integer < 1) {
            throw new InvalidArgumentException($field.' must be a positive integer.');
        }

        return $integer;
    }

    private static function timestamp(mixed $value, string $field): ?CarbonImmutable
    {
        if ($value === null || $value === '') {
            return null;
        }

        if (! is_string($value) || preg_match('/^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2}):(\d{2})(?:\.\d+)?(Z|[+-]\d{2}:\d{2})$/', $value, $matches) !== 1) {
            throw new InvalidArgumentException($field.' must be an ISO 8601 timestamp with an offset.');
        }

        if (! checkdate((int) $matches[2], (int) $matches[3], (int) $matches[1])
            || (int) $matches[4] > 23
            || (int) $matches[5] > 59
            || (int) $matches[6] > 59
            || ! self::validOffset($matches[7])
        ) {
            throw new InvalidArgumentException($field.' must be an ISO 8601 timestamp with an offset.');
        }

        try {
            return CarbonImmutable::parse($value);
        } catch (Throwable) {
            throw new InvalidArgumentException($field.' must be an ISO 8601 timestamp with an offset.');
        }
    }

    private static function validOffset(string $offset): bool
    {
        if ($offset === 'Z') {
            return true;
        }

        [$hours, $minutes] = array_map('intval', explode(':', substr($offset, 1)));

        return $hours <= 14 && $minutes <= 59 && ($hours !== 14 || $minutes === 0);
    }

    private function scheduledAfter(CarbonImmutable $after): ?CarbonImmutable
    {
        $first = $this->firstScheduledAt();

        if ($after->lessThan($first)) {
            return $first;
        }

        if ($this->intervalMinutes !== null) {
            $index = intdiv($after->getTimestamp() - $first->getTimestamp(), $this->intervalMinutes * 60) + 1;

            if ($index > $this->maxSlots()) {
                return null;
            }

            return $this->scheduledAt($index);
        }

        $timezone = $this->timezoneObject();
        $local = $after->setTimezone($timezone);
        $candidate = $this->atDailyTime($local, $timezone);

        if ($candidate->lessThanOrEqualTo($after)) {
            $candidate = $this->atDailyTime($local->startOfDay()->addDay(), $timezone);
        }

        return $candidate->utc();
    }

    private function scheduledAtOrBefore(CarbonImmutable $moment): CarbonImmutable
    {
        $first = $this->firstScheduledAt();

        if ($this->intervalMinutes !== null) {
            $steps = intdiv($moment->getTimestamp() - $first->getTimestamp(), $this->intervalMinutes * 60);

            return $this->scheduledAt($steps);
        }

        $timezone = $this->timezoneObject();
        $local = $moment->setTimezone($timezone);
        $candidate = $this->atDailyTime($local, $timezone);

        if ($candidate->greaterThan($moment)) {
            $candidate = $this->atDailyTime($local->startOfDay()->subDay(), $timezone);
        }

        return $candidate->utc();
    }

    private function dailyOccurrenceAtOrAfter(CarbonImmutable $moment, DateTimeZone $timezone): CarbonImmutable
    {
        $candidate = $this->atDailyTime($moment, $timezone);

        if ($candidate->lessThan($moment)) {
            $candidate = $this->atDailyTime($moment->startOfDay()->addDay(), $timezone);
        }

        return $candidate;
    }

    private function atDailyTime(CarbonImmutable $date, DateTimeZone $timezone): CarbonImmutable
    {
        [$hour, $minute] = explode(':', (string) $this->dailyAt);

        return $date->setTimezone($timezone)->setTime((int) $hour, (int) $minute);
    }

    private function timezoneObject(): DateTimeZone
    {
        return new DateTimeZone((string) $this->timezone);
    }

    private function maxSlots(): int
    {
        return $this->maxDurationDays * 1440;
    }
}
