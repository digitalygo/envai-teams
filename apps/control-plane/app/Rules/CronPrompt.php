<?php

declare(strict_types=1);

namespace App\Rules;

use Closure;
use Illuminate\Contracts\Validation\ValidationRule;

final class CronPrompt implements ValidationRule
{
    public function validate(string $attribute, mixed $value, Closure $fail): void
    {
        if (! is_string($value) || ! mb_check_encoding($value, 'UTF-8')) {
            $fail('The :attribute must be a valid UTF-8 string.');

            return;
        }

        if (preg_match('/\\A[\\p{Z}\\x{0009}-\\x{000D}\\x{0085}]*\\z/u', $value) === 1) {
            $fail('The :attribute must not be blank.');

            return;
        }

        if (mb_strlen($value) > (int) config('envai.crons.prompt_max_characters')) {
            $fail('The :attribute exceeds the maximum number of characters.');

            return;
        }

        if (strlen($value) > (int) config('envai.crons.prompt_max_bytes')) {
            $fail('The :attribute exceeds the maximum size.');
        }
    }
}
