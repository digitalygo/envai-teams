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
            $availableTierNumbers[(int) rtrim($t, 'kK')] = $t;
        }
        $requested = (int) rtrim($canonicalTier, 'kK');
        ksort($availableTierNumbers);

        foreach ($availableTierNumbers as $num => $tierKey) {
            if ($num >= $requested) {
                return $tierMap[$tierKey];
            }
        }

        return $tierMap[end(array_keys($availableTierNumbers))] ?? $default;
    }

    public function resolveToProviderValue(string $canonicalTier, string $providerValue, string $default): string
    {
        return $providerValue;
    }
}
