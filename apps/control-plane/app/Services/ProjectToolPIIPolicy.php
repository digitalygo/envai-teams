<?php

declare(strict_types=1);

namespace App\Services;

final class ProjectToolPIIPolicy
{
    public static function valid(mixed $value): bool
    {
        if (! is_array($value) || array_diff(array_keys($value), ['input', 'output']) !== []) {
            return false;
        }
        foreach ($value as $fields) {
            if (! is_array($fields) || count($fields) > 256) {
                return false;
            }
            foreach ($fields as $path => $mode) {
                if (! is_string($path) || strlen($path) > 512 || substr_count($path, '/') > 32 || preg_match('~^/(?:[^/\x7e]|\x7e[01])+(?:/(?:[^/\x7e]|\x7e[01])+)*$~D', $path) !== 1 || ! in_array($mode, ['none', 'required', 'optional'], true)) {
                    return false;
                }
                foreach (array_keys($fields) as $other) {
                    if ($other !== $path && (str_starts_with((string) $other, $path.'/') || str_starts_with($path, (string) $other.'/'))) {
                        return false;
                    }
                }
            }
        }

        return true;
    }
    public static function matchesInputSchema(array $policy, array $parameters): bool
    {
        foreach (array_keys($policy['input'] ?? []) as $path) {
            $schema = $parameters;
            foreach (explode('/', substr($path, 1)) as $segment) {
                $part = str_replace(['~1', '~0'], ['/', '~'], $segment);
                if (($schema['type'] ?? null) === 'array') {
                    if ($part !== '*' || ! is_array($schema['items'] ?? null)) {
                        return false;
                    }
                    $schema = $schema['items'];
                } else {
                    if ($part === '*' || ! is_array($schema['properties'][$part] ?? null)) {
                        return false;
                    }
                    $schema = $schema['properties'][$part];
                }
            }
        }

        return true;
    }
}
