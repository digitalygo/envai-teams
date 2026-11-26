<?php

declare(strict_types=1);

namespace App\Services\Billing\Data;

use App\Services\Billing\BillingException;

final readonly class ReservationContext
{
    public function __construct(
        public string $companyId,
        public string $projectId,
        public string $apiKeyId,
        public ?string $workspaceId,
        public ?string $chatId,
        public ?string $turnId,
        public string $originType,
        public string $originId,
    ) {
        foreach ([$companyId, $projectId, $apiKeyId, $originType, $originId] as $value) {
            if (trim($value) === '') {
                throw new BillingException('billing_source_unbound', 422);
            }
        }
    }

    public function toArray(): array
    {
        return [
            'company_id' => $this->companyId,
            'project_id' => $this->projectId,
            'api_key_id' => $this->apiKeyId,
            'workspace_id' => $this->workspaceId,
            'chat_id' => $this->chatId,
            'turn_id' => $this->turnId,
            'origin_type' => $this->originType,
            'origin_id' => $this->originId,
        ];
    }
}
