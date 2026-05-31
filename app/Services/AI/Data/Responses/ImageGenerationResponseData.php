<?php

declare(strict_types=1);

namespace App\Services\AI\Data\Responses;

use App\Services\AI\Data\Requests\ImageDimensionsData;

final readonly class ImageGenerationResponseData
{
    /**
     * @param  GeneratedImageData[]  $images
     * @param  array<string, mixed>  $warnings
     */
    public function __construct(
        public string $model,
        public string $provider,
        public string $prompt,
        public array $images,
        public ?ImageDimensionsData $dimensions = null,
        public ?string $aspectRatio = null,
        public ?string $format = null,
        public ?int $quality = null,
        public array $warnings = [],
    ) {}
}
