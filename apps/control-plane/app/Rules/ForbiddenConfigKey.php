<?php

declare(strict_types=1);

namespace App\Rules;

use Closure;
use Illuminate\Contracts\Validation\ValidationRule;

final class ForbiddenConfigKey implements ValidationRule
{
    public function __construct(private readonly string $key) {}

    public function validate(string $attribute, mixed $value, Closure $fail): void
    {
        if ($this->containsKey($value, $this->key)) {
            $fail("The :attribute field must not contain the key \"{$this->key}\" at any nesting depth.");
        }
    }

    private function containsKey(mixed $value, string $key): bool
    {
        if (! is_array($value)) {
            return false;
        }

        if (array_key_exists($key, $value)) {
            return true;
        }

        foreach ($value as $nested) {
            if ($this->containsKey($nested, $key)) {
                return true;
            }
        }

        return false;
    }
}
