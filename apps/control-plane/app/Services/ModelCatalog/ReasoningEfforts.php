<?php

declare(strict_types=1);

namespace App\Services\ModelCatalog;

use JsonException;
use stdClass;

final class ReasoningEfforts
{
    public const array EXPLICIT = ['none', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max'];

    public static function recorded(mixed $value): ?string
    {
        return is_string($value) && ($value === 'default' || in_array($value, self::EXPLICIT, true))
            ? $value
            : null;
    }

    /**
     * Only upstream-declared concrete levels are capabilities, not the
     * existence of recorded usage or a generic reasoning parameter.
     *
     * @return list<string>
     */
    public static function supported(mixed $rawParameters, mixed $rawReasoning): array
    {
        // Decode the original JSON without associative-array coercion: a
        // numeric-key JSON object is not an authoritative list of levels.
        if (! is_string($rawParameters) || ! is_string($rawReasoning)) {
            return [];
        }
        try {
            $parameters = json_decode($rawParameters, false, 64, JSON_THROW_ON_ERROR);
            $reasoning = json_decode($rawReasoning, false, 64, JSON_THROW_ON_ERROR);
        } catch (JsonException) {
            return [];
        }
        if (! is_array($parameters) || ! array_is_list($parameters)
            || array_filter($parameters, is_string(...)) !== $parameters
            || ! in_array('reasoning', $parameters, true)
            || ! $reasoning instanceof stdClass) {
            return [];
        }
        $efforts = $reasoning->supported_efforts ?? null;
        if (! is_array($efforts) || ! array_is_list($efforts)) {
            return [];
        }
        if (property_exists($reasoning, 'mandatory') && ! is_bool($reasoning->mandatory)) {
            return [];
        }
        $seen = [];
        foreach ($efforts as $effort) {
            if (! is_string($effort) || ! in_array($effort, self::EXPLICIT, true) || isset($seen[$effort])) {
                return [];
            }
            $seen[$effort] = true;
        }

        return ($reasoning->mandatory ?? false) ? array_values(array_filter($efforts, static fn (string $effort): bool => $effort !== 'none')) : $efforts;
    }
}
