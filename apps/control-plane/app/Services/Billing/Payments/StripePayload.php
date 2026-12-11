<?php

declare(strict_types=1);

namespace App\Services\Billing\Payments;

final class StripePayload
{
    public static function string(array $data, string $key): ?string
    {
        $value = $data[$key] ?? null;

        return is_string($value) && $value !== '' ? $value : null;
    }

    public static function int(array $data, string $key): ?int
    {
        $value = $data[$key] ?? null;

        return is_int($value) ? $value : (is_numeric($value) ? (int) $value : null);
    }

    public static function bool(array $data, string $key): bool
    {
        return ($data[$key] ?? false) === true;
    }

    public static function array(array $data, string $key): array
    {
        $value = $data[$key] ?? null;

        return is_array($value) ? $value : [];
    }

    public static function id(mixed $value): ?string
    {
        if (is_string($value) && $value !== '') {
            return $value;
        }

        if (is_array($value)) {
            return self::string($value, 'id');
        }

        return null;
    }

    public static function metadata(array $data): array
    {
        $metadata = self::array($data, 'metadata');
        $strings = [];

        foreach ($metadata as $key => $value) {
            if (is_string($key) && is_string($value)) {
                $strings[$key] = $value;
            }
        }

        return $strings;
    }
}
