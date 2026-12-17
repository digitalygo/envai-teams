<?php

declare(strict_types=1);

namespace App\Services\ModelCatalog\Data;

use Carbon\CarbonImmutable;

final readonly class ModelCatalogEntry
{
    /**
     * @param  array<string, mixed>|null  $pricing
     * @param  array<string, mixed>  $architecture
     * @param  list<string>|null  $supportedParameters
     * @param  array<string, mixed>|null  $defaultParameters
     * @param  array<string, mixed>|null  $reasoning
     * @param  array<string, mixed>|null  $aliasTarget
     */
    public function __construct(
        public string $id,
        public string $provider,
        public string $displayName,
        public CarbonImmutable $releasedAt,
        public ?string $description,
        public ?string $canonicalSlug,
        public ?string $huggingFaceId,
        public ?int $contextLength,
        public ?int $maxCompletionTokens,
        public ?array $pricing,
        public array $architecture,
        public ?array $supportedParameters,
        public ?array $defaultParameters,
        public ?array $reasoning,
        public ?string $knowledgeCutoff,
        public ?string $upstreamExpirationDate,
        public ?array $aliasTarget,
        public ?bool $isModerated,
        public string $payloadHash,
        public ?array $catalogMetadata = null,
    ) {}
}
