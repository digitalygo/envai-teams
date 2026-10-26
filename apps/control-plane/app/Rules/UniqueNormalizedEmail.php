<?php

declare(strict_types=1);

namespace App\Rules;

use App\Models\User;
use Closure;
use Illuminate\Contracts\Validation\ValidationRule;

final class UniqueNormalizedEmail implements ValidationRule
{
    public function validate(string $attribute, mixed $value, Closure $fail): void
    {
        if (! is_string($value) || User::query()->whereRaw('lower(btrim(email)) = ?', [User::normalizeEmail($value)])->exists()) {
            $fail('The email has already been taken.');
        }
    }
}
