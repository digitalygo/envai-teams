<?php

declare(strict_types=1);

namespace App\Services\Billing;

use App\Services\Billing\Data\ResetSchedule;
use Carbon\CarbonImmutable;
use Carbon\CarbonTimeZone;

final class SpendPeriodCalculator
{
    public function bounds(ResetSchedule $schedule, CarbonImmutable $at): array
    {
        $index = $this->indexFor($schedule, $at);
        $start = $this->boundary($schedule, $index);
        $end = $this->boundary($schedule, $index + 1);

        return [$start->utc(), $end->utc()];
    }

    public function nextBoundary(ResetSchedule $schedule, CarbonImmutable $at): CarbonImmutable
    {
        [, $end] = $this->bounds($schedule, $at);

        return $end;
    }

    private function indexFor(ResetSchedule $schedule, CarbonImmutable $at): int
    {
        $zone = new CarbonTimeZone($schedule->timezone);
        $anchor = CarbonImmutable::instance($schedule->anchorAt)->setTimezone($zone);
        $local = $at->setTimezone($zone);

        if ($schedule->unit === 'month') {
            $months = ($local->year - $anchor->year) * 12 + ($local->month - $anchor->month);
            $index = intdiv($months, $schedule->every);
        } else {
            $secondsPerStep = match ($schedule->unit) {
                'hour' => 3600 * $schedule->every,
                'day' => 86400 * $schedule->every,
                'week' => 604800 * $schedule->every,
            };
            $index = intdiv($local->getTimestamp() - $anchor->getTimestamp(), $secondsPerStep);
        }

        $guard = 0;

        while ($this->boundary($schedule, $index + 1)->lessThanOrEqualTo($local)) {
            $index++;
            $guard++;

            if ($guard > 1000) {
                throw new BillingException('billing_limit_invalid', 422);
            }
        }

        while ($this->boundary($schedule, $index)->greaterThan($local)) {
            $index--;
            $guard++;

            if ($guard > 1000) {
                throw new BillingException('billing_limit_invalid', 422);
            }
        }

        return $index;
    }

    private function boundary(ResetSchedule $schedule, int $index): CarbonImmutable
    {
        $zone = new CarbonTimeZone($schedule->timezone);
        $anchor = CarbonImmutable::instance($schedule->anchorAt)->setTimezone($zone);

        return match ($schedule->unit) {
            'hour' => $anchor->addSeconds($index * $schedule->every * 3600),
            'day' => $anchor->addDays($index * $schedule->every),
            'week' => $anchor->addWeeks($index * $schedule->every),
            'month' => $anchor->addMonthsNoOverflow($index * $schedule->every),
        };
    }
}
