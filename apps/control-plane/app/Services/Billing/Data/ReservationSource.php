<?php

declare(strict_types=1);

namespace App\Services\Billing\Data;

use App\Models\BillingReservation;
use App\Services\Billing\BillingException;

final readonly class ReservationSource
{
    public function __construct(
        public string $kind,
        public string $sourceId,
        public ?string $ownerToken,
        public ?string $claimToken,
        public ?int $fence,
    ) {
        if (! in_array($kind, [BillingReservation::SOURCE_AI_INVOCATION, BillingReservation::SOURCE_MEDIA_GENERATION], true)) {
            throw new BillingException('billing_source_unbound', 422);
        }

        if (trim($sourceId) === '') {
            throw new BillingException('billing_source_unbound', 422);
        }

        if (($claimToken === null) !== ($fence === null)) {
            throw new BillingException('billing_source_unbound', 422);
        }

        if ($fence !== null && $fence < 1) {
            throw new BillingException('billing_source_unbound', 422);
        }
    }

    public function isAiInvocation(): bool
    {
        return $this->kind === BillingReservation::SOURCE_AI_INVOCATION;
    }

    public function isMediaGeneration(): bool
    {
        return $this->kind === BillingReservation::SOURCE_MEDIA_GENERATION;
    }
}
