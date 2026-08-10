<?php

declare(strict_types=1);

namespace App\Services\AI\Helpers;

final class AspectRatioNormalizer
{
    private const FALLBACK = '1:1';

    public function normalize(?string $aspectRatio): string
    {
        if ($aspectRatio === null || $aspectRatio === '') {
            return self::FALLBACK;
        }

        if ($aspectRatio === 'as_input_image') {
            return self::FALLBACK;
        }

        return $aspectRatio;
    }

    public function mapToProvider(string $canonicalRatio, string $providerValue, ?string $asInputImageValue = null): string
    {
        if ($canonicalRatio === 'as_input_image' && $asInputImageValue !== null) {
            return $asInputImageValue;
        }

        if ($canonicalRatio === 'as_input_image') {
            return self::FALLBACK;
        }

        return $canonicalRatio;
    }

    /**
     * @param  array<int, string>  $supportedRatios
     */
    public function validateOrFallback(string $ratio, array $supportedRatios): string
    {
        if (in_array($ratio, $supportedRatios, true)) {
            return $ratio;
        }

        return self::FALLBACK;
    }
}
