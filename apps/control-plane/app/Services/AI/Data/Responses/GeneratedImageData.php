<?php

declare(strict_types=1);

namespace App\Services\AI\Data\Responses;

use App\Services\AI\Data\Requests\ImageDimensionsData;

final readonly class GeneratedImageData
{
    public function __construct(
        public ?string $providerAssetId,
        public ?string $mimeType,
        public ?string $binaryPayload,
        public ?string $sourceUrl,
        public ?ImageDimensionsData $dimensions = null,
        public string $format = 'png',
        public ?int $quality = null,
    ) {}
}
