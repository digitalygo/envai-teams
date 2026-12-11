<?php

declare(strict_types=1);

namespace App\Services\Billing;

use Brick\Math\BigDecimal;
use Brick\Math\RoundingMode;

final readonly class Money
{
    public const int SCALE = 12;

    private function __construct(private BigDecimal $amount) {}

    public static function zero(): self
    {
        return new self(BigDecimal::zero()->toScale(self::SCALE));
    }

    public static function fromDecimal(string $amount): self
    {
        if (! preg_match('/^-?(?:0|[1-9][0-9]{0,17})(?:\.[0-9]{1,12})?$/D', $amount)) {
            throw new BillingException('billing_invalid_amount', 422);
        }

        try {
            return new self(BigDecimal::of($amount)->toScale(self::SCALE, RoundingMode::Unnecessary));
        } catch (\Throwable) {
            throw new BillingException('billing_invalid_amount', 422);
        }
    }

    public static function fromMinorUnits(int $minor, int $scale = 2): self
    {
        try {
            return new self(BigDecimal::ofUnscaledValue($minor, $scale)->toScale(self::SCALE, RoundingMode::Unnecessary));
        } catch (\Throwable) {
            throw new BillingException('billing_invalid_amount', 422);
        }
    }

    public static function fromMicros(int|string $micros): self
    {
        try {
            return new self(BigDecimal::ofUnscaledValue($micros, 6)->toScale(self::SCALE, RoundingMode::Unnecessary));
        } catch (\Throwable) {
            throw new BillingException('billing_invalid_amount', 422);
        }
    }

    public function add(self $other): self
    {
        return new self($this->amount->plus($other->amount));
    }

    public function subtract(self $other): self
    {
        return new self($this->amount->minus($other->amount));
    }

    public function negate(): self
    {
        return new self($this->amount->negated());
    }

    public function absolute(): self
    {
        return new self($this->amount->abs());
    }

    public function compare(self $other): int
    {
        return $this->amount->compareTo($other->amount);
    }

    public function isZero(): bool
    {
        return $this->amount->isZero();
    }

    public function isPositive(): bool
    {
        return $this->amount->isPositive();
    }

    public function isNegative(): bool
    {
        return $this->amount->isNegative();
    }

    public function toDecimalString(): string
    {
        return (string) $this->amount->toScale(self::SCALE, RoundingMode::Unnecessary);
    }

    public function toMinorUnits(int $scale = 2): int
    {
        try {
            return $this->amount
                ->multipliedBy(10 ** $scale)
                ->toScale(0, RoundingMode::Unnecessary)
                ->toBigInteger()
                ->toInt();
        } catch (\Throwable) {
            throw new BillingException('billing_amount_not_representable_in_minor_units', 422);
        }
    }
}
