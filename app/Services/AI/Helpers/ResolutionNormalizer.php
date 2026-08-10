<?php

declare(strict_types=1);

namespace App\Services\AI\Helpers;

use App\Services\AI\Data\Requests\ImageDimensionsData;

final class ResolutionNormalizer
{
    /**
     * @param  array<string, array{width: int, height: int}>  $presetMap
     */
    public function resolve(string $resolution, array $presetMap): ?ImageDimensionsData
    {
        if (isset($presetMap[$resolution])) {
            $preset = $presetMap[$resolution];

            return new ImageDimensionsData($preset['width'], $preset['height']);
        }

        $tiers = array_keys($presetMap);
        $mapped = [];
        foreach ($tiers as $t) {
            $mapped[CanonicalResolutionTier::tierToFloat($t)] = $t;
        }
        $numericTiers = array_keys($mapped);
        $requested = CanonicalResolutionTier::tierToFloat($resolution);

        sort($numericTiers);

        foreach ($numericTiers as $tier) {
            if ($tier >= $requested) {
                $key = $mapped[$tier];

                return new ImageDimensionsData(
                    $presetMap[$key]['width'],
                    $presetMap[$key]['height'],
                );
            }
        }

        $highest = end($numericTiers);
        $key = $mapped[$highest];

        return new ImageDimensionsData(
            $presetMap[$key]['width'],
            $presetMap[$key]['height'],
        );
    }
}
