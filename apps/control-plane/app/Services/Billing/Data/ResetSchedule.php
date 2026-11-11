<?php

declare(strict_types=1);

namespace App\Services\Billing\Data;

use App\Services\Billing\BillingException;
use DateTimeImmutable;
use DateTimeZone;

final readonly class ResetSchedule
{
    public const array UNITS = ['hour', 'day', 'week', 'month'];

    public function __construct(
        public string $unit,
        public int $every,
        public DateTimeImmutable $anchorAt,
        public string $timezone,
    ) {
        if (! in_array($unit, self::UNITS, true)) {
            throw new BillingException('billing_limit_invalid', 422);
        }

        if ($every < 1) {
            throw new BillingException('billing_limit_invalid', 422);
        }

        if (! in_array($timezone, timezone_identifiers_list(DateTimeZone::ALL_WITH_BC), true)) {
            throw new BillingException('billing_limit_invalid', 422);
        }
    }

    public static function fromArray(array $data): self
    {
        $anchor = $data['anchor_at'] ?? null;
        $timezone = $data['timezone'] ?? null;

        if (! is_string($anchor) || ! is_string($timezone) || $timezone === '') {
            throw new BillingException('billing_limit_invalid', 422);
        }

        try {
            $anchorAt = new DateTimeImmutable($anchor);
        } catch (\Throwable) {
            throw new BillingException('billing_limit_invalid', 422);
        }

        return new self(
            (string) ($data['unit'] ?? ''),
            (int) ($data['every'] ?? 0),
            $anchorAt,
            $timezone,
        );
    }

    public function equals(?self $other): bool
    {
        return $other !== null
            && $this->unit === $other->unit
            && $this->every === $other->every
            && $this->anchorAt->getTimestamp() === $other->anchorAt->getTimestamp()
            && $this->timezone === $other->timezone;
    }

    public function toArray(): array
    {
        return [
            'unit' => $this->unit,
            'every' => $this->every,
            'anchor_at' => $this->anchorAt->setTimezone(new DateTimeZone('UTC'))->format(DATE_ATOM),
            'timezone' => $this->timezone,
        ];
    }
}
