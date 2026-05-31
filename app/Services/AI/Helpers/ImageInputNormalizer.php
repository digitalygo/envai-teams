<?php

declare(strict_types=1);

namespace App\Services\AI\Helpers;

use App\Services\AI\Data\Requests\InputImageData;

final class ImageInputNormalizer
{
    /**
     * @param  InputImageData[]  $images
     * @return array<int, string>
     */
    public function toUriArray(array $images): array
    {
        return array_map(function (InputImageData $image): string {
            if ($image->type->value === 'url') {
                return $image->payload;
            }

            if ($image->type->value === 'base64') {
                if (str_starts_with($image->payload, 'data:')) {
                    return $image->payload;
                }

                $mime = $image->mimeType ?? 'image/png';

                return "data:{$mime};base64,{$image->payload}";
            }

            return $image->payload;
        }, $images);
    }

    /**
     * @param  InputImageData[]  $images
     */
    public function firstUri(array $images): ?string
    {
        if (empty($images)) {
            return null;
        }

        return $this->toUriArray([$images[0]])[0];
    }

    /**
     * @param  InputImageData[]|null  $images
     * @return array<int, string>
     */
    public function normalizeForProvider(?array $images, bool $singleImage): ?array
    {
        if ($images === null || $images === []) {
            return $singleImage ? null : [];
        }

        if ($singleImage) {
            return [$this->firstUri($images)];
        }

        return $this->toUriArray($images);
    }
}
