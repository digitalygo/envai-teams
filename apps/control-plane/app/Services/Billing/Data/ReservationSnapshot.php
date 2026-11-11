<?php

declare(strict_types=1);

namespace App\Services\Billing\Data;

use App\Models\BillingReservation;
use App\Services\Billing\Money;

final readonly class ReservationSnapshot
{
    public function __construct(
        public string $id,
        public string $status,
        public string $companyId,
        public string $projectId,
        public string $apiKeyId,
        public ?string $workspaceId,
        public ?string $chatId,
        public ?string $turnId,
        public string $sourceKind,
        public string $sourceId,
        public string $maxAmount,
        public ?string $settledAmount,
        public ?string $sourceAmount,
        public ?string $sourceCurrency,
        public string $currency,
        public ?string $projectPeriodId,
        public ?string $apiKeyPeriodId,
        public ?string $mediaAggregateState,
        public ?string $mediaAdmissionDay,
    ) {}

    public static function fromModel(BillingReservation $reservation): self
    {
        return new self(
            (string) $reservation->getKey(),
            (string) $reservation->status,
            (string) $reservation->company_id,
            (string) $reservation->project_id,
            (string) $reservation->api_key_id,
            $reservation->workspace_id,
            $reservation->chat_id,
            $reservation->turn_id,
            (string) $reservation->source_kind,
            (string) $reservation->source_id,
            Money::fromDecimal((string) $reservation->max_amount)->toDecimalString(),
            $reservation->settled_amount === null ? null : Money::fromDecimal((string) $reservation->settled_amount)->toDecimalString(),
            $reservation->source_amount === null ? null : Money::fromDecimal((string) $reservation->source_amount)->toDecimalString(),
            $reservation->source_currency,
            (string) $reservation->currency,
            $reservation->project_period_id,
            $reservation->api_key_period_id,
            $reservation->media_aggregate_state,
            $reservation->media_admission_day?->toDateString(),
        );
    }

    public function toArray(): array
    {
        return [
            'id' => $this->id,
            'status' => $this->status,
            'company_id' => $this->companyId,
            'project_id' => $this->projectId,
            'api_key_id' => $this->apiKeyId,
            'workspace_id' => $this->workspaceId,
            'chat_id' => $this->chatId,
            'turn_id' => $this->turnId,
            'source_kind' => $this->sourceKind,
            'source_id' => $this->sourceId,
            'max_amount' => $this->maxAmount,
            'settled_amount' => $this->settledAmount,
            'source_amount' => $this->sourceAmount,
            'source_currency' => $this->sourceCurrency,
            'currency' => $this->currency,
            'project_period_id' => $this->projectPeriodId,
            'api_key_period_id' => $this->apiKeyPeriodId,
            'media_aggregate_state' => $this->mediaAggregateState,
            'media_admission_day' => $this->mediaAdmissionDay,
        ];
    }
}
