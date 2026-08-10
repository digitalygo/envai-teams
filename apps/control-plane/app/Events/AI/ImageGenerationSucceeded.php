<?php

declare(strict_types=1);

namespace App\Events\AI;

final readonly class ImageGenerationSucceeded
{
    public function __construct(
        public string $requestId,
    ) {}
}
