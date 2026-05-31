<?php

declare(strict_types=1);

namespace App\Services\AI\Contracts;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\NormalizedFailureData;

interface GeneratesImages
{
    /**
     * @return array<string, mixed>
     */
    public function buildProviderPayload(ImageGenerationRequestData $request): array;

    /**
     * @param  array<string, mixed>  $payload
     */
    public function interpretLifecyclePayload(array $payload, ImageGenerationRequestRecord $record): LifecycleUpdateData;

    /**
     * @param  array<string, mixed>  $payload
     */
    public function normalizeSuccess(array $payload, ImageGenerationRequestRecord $record): ImageGenerationResponseData;

    /**
     * @param  array<string, mixed>  $payload
     */
    public function normalizeFailure(array $payload, ImageGenerationRequestRecord $record): NormalizedFailureData;
}
