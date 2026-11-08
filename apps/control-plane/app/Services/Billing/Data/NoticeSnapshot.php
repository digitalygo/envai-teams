<?php

declare(strict_types=1);

namespace App\Services\Billing\Data;

use App\Models\BillingNotice;

final readonly class NoticeSnapshot
{
    public function __construct(
        public string $eventId,
        public string $companyId,
        public ?string $projectId,
        public ?string $apiKeyId,
        public ?string $chatId,
        public ?string $turnId,
        public string $type,
        public string $reason,
        public string $scope,
        public array $publicData,
        public string $status,
        public int $walletRevision,
        public ?string $dispatchedAt,
    ) {}

    public static function fromModel(BillingNotice $notice): self
    {
        return new self(
            (string) $notice->getKey(),
            (string) $notice->company_id,
            $notice->project_id,
            $notice->api_key_id,
            $notice->chat_id,
            $notice->turn_id,
            (string) $notice->type,
            (string) $notice->reason,
            (string) $notice->scope,
            is_array($notice->public_data) ? $notice->public_data : [],
            (string) $notice->status,
            (int) $notice->wallet_revision,
            $notice->dispatched_at?->toIso8601String(),
        );
    }

    public function toArray(): array
    {
        return [
            'id' => $this->eventId,
            'company_id' => $this->companyId,
            'project_id' => $this->projectId,
            'api_key_id' => $this->apiKeyId,
            'chat_id' => $this->chatId,
            'turn_id' => $this->turnId,
            'type' => $this->type,
            'reason' => $this->reason,
            'scope' => $this->scope,
            'public_data' => $this->publicData,
            'status' => $this->status,
            'wallet_revision' => $this->walletRevision,
            'dispatched_at' => $this->dispatchedAt,
        ];
    }
}
