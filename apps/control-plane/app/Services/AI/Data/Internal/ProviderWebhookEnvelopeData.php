<?php

declare(strict_types=1);

namespace App\Services\AI\Data\Internal;

final readonly class ProviderWebhookEnvelopeData
{
    /**
     * @param  array<string, mixed>  $payload
     * @param  array<string, mixed>  $meta
     */
    public function __construct(
        public ?string $providerEventId,
        public ?string $providerRequestId,
        public ?string $providerJobId,
        public ?string $callbackToken,
        public array $payload,
        public array $meta = [],
        public bool $syntheticFailure = false,
    ) {}
}
