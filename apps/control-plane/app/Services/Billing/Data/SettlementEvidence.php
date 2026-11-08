<?php

declare(strict_types=1);

namespace App\Services\Billing\Data;

use App\Services\Billing\BillingException;
use App\Services\Billing\Money;

final readonly class SettlementEvidence
{
    public function __construct(
        public bool $known,
        public ?Money $amount,
        public ?string $sourceAmount,
        public ?string $sourceCurrency,
        public ?string $observationId,
        public string $observationKey,
        public ?string $reason,
        public ?string $mediaAdmissionDay,
        public ?string $mediaCategory,
    ) {
        if ($known && $amount === null) {
            throw new BillingException('billing_settlement_source_required', 409);
        }

        if (! $known && $amount !== null) {
            throw new BillingException('billing_settlement_mismatch', 409);
        }

        if (trim($observationKey) === '') {
            throw new BillingException('billing_settlement_source_required', 409);
        }
    }

    public static function known(
        Money $amount,
        ?string $sourceAmount,
        ?string $sourceCurrency,
        ?string $observationId,
        string $observationKey,
        ?string $mediaAdmissionDay = null,
        ?string $mediaCategory = null,
    ): self {
        return new self(true, $amount, $sourceAmount, $sourceCurrency, $observationId, $observationKey, null, $mediaAdmissionDay, $mediaCategory);
    }

    public static function unknown(
        ?string $sourceCurrency,
        ?string $observationId,
        string $observationKey,
        string $reason,
        ?string $mediaAdmissionDay = null,
        ?string $mediaCategory = null,
    ): self {
        return new self(false, null, null, $sourceCurrency, $observationId, $observationKey, $reason, $mediaAdmissionDay, $mediaCategory);
    }
}
