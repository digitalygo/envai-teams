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
    ) {}
}
