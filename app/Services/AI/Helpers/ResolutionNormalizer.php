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
        $numericTiers = array_map(fn (string $t): int => (int) rtrim($t, 'kK'), $tiers);
        $requested = (int) rtrim($resolution, 'kK');

        sort($numericTiers);

        foreach ($numericTiers as $tier) {
            if ($tier >= $requested) {
                $key = "{$tier}k";

                return new ImageDimensionsData(
                    $presetMap[$key]['width'],
                    $presetMap[$key]['height'],
                );
            }
        }

        $highest = end($numericTiers);
        $key = "{$highest}k";

        return new ImageDimensionsData(
            $presetMap[$key]['width'],
            $presetMap[$key]['height'],
        );
    }
}
