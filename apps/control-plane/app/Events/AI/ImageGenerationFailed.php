<?php

declare(strict_types=1);

namespace App\Events\AI;

use App\Services\AI\Data\Responses\NormalizedFailureData;

final readonly class ImageGenerationFailed
{
    public function __construct(
        public string $requestId,
        public NormalizedFailureData $failure,
    ) {}
}
