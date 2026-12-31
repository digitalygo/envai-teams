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
            $parts = array_map(static fn (string $segment): string => str_replace(['~1', '~0'], ['/', '~'], $segment), explode('/', substr($path, 1)));
            if (! self::matchesPath($parameters, $parts, $parameters, 0)) {
                return false;
            }
        }

        return true;
    }

    private static function matchesPath(array $schema, array $parts, array $root, int $depth): bool
    {
        if ($depth > 64) {
            return false;
        }
        if ($parts === []) {
            return true;
        }
        $ref = $schema['$ref'] ?? null;
        if (is_string($ref) && str_starts_with($ref, '#/')) {
            $target = $root;
            foreach (explode('/', substr($ref, 2)) as $segment) {
                $part = str_replace(['~1', '~0'], ['/', '~'], $segment);
                if (! is_array($target[$part] ?? null)) {
                    return false;
                }
                $target = $target[$part];
            }
            if (self::matchesPath($target, $parts, $root, $depth + 1)) {
                return true;
            }
        }
        foreach (['oneOf', 'anyOf', 'allOf'] as $keyword) {
            foreach ($schema[$keyword] ?? [] as $branch) {
                if (is_array($branch) && self::matchesPath($branch, $parts, $root, $depth + 1)) {
                    return true;
                }
            }
        }
        $part = array_shift($parts);
        if ($part === '*') {
            return is_array($schema['items'] ?? null) && self::matchesPath($schema['items'], $parts, $root, $depth + 1);
        }

        return is_array($schema['properties'][$part] ?? null) && self::matchesPath($schema['properties'][$part], $parts, $root, $depth + 1);
    }
}
