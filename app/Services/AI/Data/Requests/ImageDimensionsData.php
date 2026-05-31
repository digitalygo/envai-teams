<?php

declare(strict_types=1);

namespace App\Services\AI\Data\Requests;

final readonly class ImageDimensionsData
{
    public function __construct(
        public int $width,
        public int $height,
    ) {}

    public function toArray(): array
    {
        return ['width' => $this->width, 'height' => $this->height];
    }
}
