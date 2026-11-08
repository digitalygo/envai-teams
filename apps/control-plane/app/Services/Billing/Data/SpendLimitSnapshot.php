<?php

declare(strict_types=1);

namespace App\Services\Billing\Data;

final readonly class SpendLimitSnapshot
{
    public function __construct(
        public string $companyId,
        public string $projectId,
        public ?string $apiKeyId,
        public ?string $amount,
        public ?ResetSchedule $reset,
        public ?SpendPeriodSnapshot $period,
        public bool $canManage,
    ) {}

    public function scope(): string
    {
        return $this->apiKeyId === null ? 'project' : 'api_key';
    }

    public function scopeId(): string
    {
        return $this->apiKeyId ?? $this->projectId;
    }

    public function toArray(): array
    {
        return [
            'scope' => $this->scope(),
            'scope_id' => $this->scopeId(),
            'project_id' => $this->projectId,
            'api_key_id' => $this->apiKeyId,
            'amount' => $this->amount,
            'reset' => $this->reset?->toArray(),
            'period' => $this->period?->toArray(),
            'can_manage' => $this->canManage,
        ];
    }
}
