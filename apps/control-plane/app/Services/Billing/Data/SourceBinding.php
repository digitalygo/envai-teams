<?php

declare(strict_types=1);

namespace App\Services\Billing\Data;

final readonly class SourceBinding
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
        public string $sourceKind,
        public string $sourceId,
        public ?string $mediaAdmissionDay,
        public ?string $mediaCategory,
    ) {}
}
