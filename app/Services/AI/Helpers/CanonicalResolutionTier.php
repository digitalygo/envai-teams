<?php

declare(strict_types=1);

namespace App\Services\AI\Helpers;

use App\Services\AI\Data\Requests\ImageDimensionsData;

final class CanonicalResolutionTier
{
    /**
     * @var array<string, float>
     */
    private const array CANONICAL_TIER_FLOATS = [
        '0.5k' => 0.5,
        '1k' => 1.0,
        '2k' => 2.0,
        '3k' => 3.0,
        '4k' => 4.0,
    ];

    /**
     * @var array<float, int>
     */
    private const array TIER_TO_SHORTEST_SIDE = [
        0.5 => 512,
        1.0 => 1024,
        2.0 => 2048,
        3.0 => 3072,
        4.0 => 4096,
    ];

    private const int MAX_DERIVED_EDGE = 16384;

    private const int MAX_DERIVED_MEGAPIXELS = 70;

    /**
     * @var array<int, string>
     */
    public static function canonicalTiers(): array
    {
        return array_keys(self::CANONICAL_TIER_FLOATS);
    }

    public static function tierToFloat(string $resolution): float
    {
        $resolution = mb_strtolower($resolution);

        if (isset(self::CANONICAL_TIER_FLOATS[$resolution])) {
            return self::CANONICAL_TIER_FLOATS[$resolution];
        }

        $numericPart = rtrim($resolution, 'k');

        return (float) $numericPart;
    }

    public static function isValidCanonicalTier(string $resolution): bool
    {
        return isset(self::CANONICAL_TIER_FLOATS[mb_strtolower($resolution)]);
    }

    /**
     * Convert a canonical resolution tier to dimensions.
     * When an aspect ratio is supplied, dimensions are derived from the
     * tier (shortest side) and the ratio; otherwise square dimensions are used.
     */
    public static function toDimensions(string $resolution, ?string $aspectRatio = null): ?ImageDimensionsData
    {
        $tier = self::tierToFloat($resolution);

        $side = self::TIER_TO_SHORTEST_SIDE[$tier] ?? null;
        if ($side === null) {
            return null;
        }

        if ($aspectRatio === null || $aspectRatio === '' || $aspectRatio === '0' || $aspectRatio === 'as_input_image') {
            return new ImageDimensionsData($side, $side);
        }

        $parts = explode(':', $aspectRatio);
        if (count($parts) !== 2) {
            return new ImageDimensionsData($side, $side);
        }

        $w = (float) $parts[0];
        $h = (float) $parts[1];
        if ($w <= 0 || $h <= 0) {
            return new ImageDimensionsData($side, $side);
        }

        $ratio = $w / $h;

        if ($ratio >= 1.0) {
            $w = (int) round($side * $ratio);
            $h = $side;
        } else {
            $h = (int) round($side / $ratio);
            $w = $side;
        }

        if ($w > self::MAX_DERIVED_EDGE || $h > self::MAX_DERIVED_EDGE) {
            return null;
        }

        $megapixels = (int) round(($w * $h) / 1_000_000);
        if ($megapixels > self::MAX_DERIVED_MEGAPIXELS) {
            return null;
        }

        return new ImageDimensionsData($w, $h);
    }

    /**
     * Find the nearest higher tier among available tiers.
     * If no higher tier exists, return the highest available.
     */
    public static function nearestHigher(string $resolution, array $availableCanonicalTiers): ?string
    {
        $requested = self::tierToFloat($resolution);

        $availableFloats = [];
        foreach ($availableCanonicalTiers as $t) {
            $availableFloats[self::tierToFloat($t)] = $t;
        }

        ksort($availableFloats);

        foreach ($availableFloats as $tierFloat => $tierKey) {
            if ($tierFloat >= $requested) {
                return $tierKey;
            }
        }

        $last = array_key_last($availableFloats);

        return $last !== null ? $availableFloats[$last] : null;
    }
}
