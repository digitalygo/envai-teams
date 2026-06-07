<?php

declare(strict_types=1);

namespace App\Services\AI\Helpers;

final class ResolutionTierResolver
{
    /**
     * @param  array<string, string>  $tierMap
     */
    public function resolve(string $canonicalTier, array $tierMap, string $default): string
    {
        if (isset($tierMap[$canonicalTier])) {
            return $tierMap[$canonicalTier];
        }

        $availableTierNumbers = [];
        foreach (array_keys($tierMap) as $t) {
            $availableTierNumbers[(string) CanonicalResolutionTier::tierToFloat($t)] = $t;
        }
        $requested = CanonicalResolutionTier::tierToFloat($canonicalTier);
        ksort($availableTierNumbers, SORT_NUMERIC);

        foreach ($availableTierNumbers as $num => $tierKey) {
            if ((float) $num >= $requested) {
                return $tierMap[$tierKey];
            }
        }

        return $tierMap[end(array_keys($tierMap))] ?? $default;
    }

    public function resolveToProviderValue(string $canonicalTier, string $providerValue, string $default): string
    {
        return $providerValue;
    }
}
