<?php

declare(strict_types=1);

namespace App\Services\Billing\Data;

final readonly class AdmissionSnapshot
{
    public function __construct(
        public bool $allowed,
        public ?string $reason,
        public ?string $scope,
        public string $available,
        public ?string $projectRemaining,
        public ?string $apiKeyRemaining,
    ) {}

    public function toArray(): array
    {
        return [
            'allowed' => $this->allowed,
            'reason' => $this->reason,
            'scope' => $this->scope,
            'available' => $this->available,
            'project_remaining' => $this->projectRemaining,
            'api_key_remaining' => $this->apiKeyRemaining,
        ];
    }
}
