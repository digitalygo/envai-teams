<?php

declare(strict_types=1);

namespace App\Rules;

use Closure;
use Illuminate\Contracts\Validation\ValidationRule;
use Illuminate\Validation\ValidationException;

final class SkillDescription implements ValidationRule
{
    private const string MESSAGE = 'The description must contain non-blank UTF-8 text without NUL bytes and must not exceed 65535 characters.';

    public static function isValid(mixed $value): bool
    {
        return is_string($value)
            && mb_check_encoding($value, 'UTF-8')
            && ! str_contains($value, "\0")
            && mb_strlen($value) <= 65535
            && preg_match('/[^\p{Z}\p{Cc}\p{Cf}]/u', $value) === 1;
    }

    public static function requireValid(mixed $value): void
    {
        if (! self::isValid($value)) {
            throw ValidationException::withMessages(['description' => [self::MESSAGE]]);
        }
    }

    public function validate(string $attribute, mixed $value, Closure $fail): void
    {
        if (! self::isValid($value)) {
            $fail(self::MESSAGE);
        }
    }
}
