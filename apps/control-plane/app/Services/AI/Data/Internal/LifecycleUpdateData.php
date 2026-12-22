<?php

declare(strict_types=1);

namespace App\Services\AI\Data\Internal;

use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\NormalizedFailureData;
use App\Services\AI\Data\Responses\PriceData;
use App\Services\AI\Enums\GenerationStatus;

final readonly class LifecycleUpdateData
{
    /**
     * @param  array<string, mixed>  $meta
     */
    public function __construct(
        public GenerationStatus $status,
        public ?ImageGenerationResponseData $response = null,
        public ?NormalizedFailureData $failure = null,
        public array $meta = [],
        public ?PriceData $price = null,
        public bool $providerConfirmedFailure = false,
        public ?string $failureCertaintyOrigin = null,
        public bool $priceEvidenceRejected = false,
        public ?array $priceObservation = null,
    ) {}

    public function withFailureCertaintyOrigin(string $origin): self
    {
        return new self(
            status: $this->status,
            response: $this->response,
            failure: $this->failure,
            meta: $this->meta,
            price: $this->price,
            providerConfirmedFailure: $this->providerConfirmedFailure,
            failureCertaintyOrigin: $origin,
            priceEvidenceRejected: $this->priceEvidenceRejected,
            priceObservation: $this->priceObservation,
        );
    }

    public function withProviderConfirmedFailure(bool $confirmed): self
    {
        return new self(
            status: $this->status,
            response: $this->response,
            failure: $this->failure,
            meta: $this->meta,
            price: $this->price,
            providerConfirmedFailure: $confirmed,
            failureCertaintyOrigin: $confirmed ? $this->failureCertaintyOrigin : null,
            priceEvidenceRejected: $this->priceEvidenceRejected,
            priceObservation: $this->priceObservation,
        );
    }
}
