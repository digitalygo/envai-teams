<?php

declare(strict_types=1);

namespace App\Services\AI\Data\Internal;

use App\Services\AI\Data\Responses\PriceData;
use App\Services\AI\Enums\GenerationStatus;

final readonly class ProviderSubmissionResultData
{
    /**
     * @param  array<string, mixed>  $meta
     */
    public function __construct(
        public ?string $providerRequestId,
        public ?string $providerJobId,
        public GenerationStatus $status,
        public array $meta = [],
        public bool $providerConfirmedFailure = false,
        public ?PriceData $price = null,
        public bool $priceEvidenceRejected = false,
        public ?array $priceObservation = null,
    ) {}
}
