<?php

declare(strict_types=1);

namespace App\Events\AI;

use App\Services\AI\Enums\GenerationStatus;

final readonly class ImageGenerationFinalized
{
    public function __construct(
        public string $requestId,
        public GenerationStatus $status,
    ) {}
}
