<?php

declare(strict_types=1);

namespace App\Rules;

use Closure;
use Illuminate\Contracts\Validation\ValidationRule;

final class WorkspaceFilePath implements ValidationRule
{
    public function __construct(
        private readonly bool $allowRoot = false,
        private readonly int $maxBytes = 1024,
        private readonly int $maxSegmentBytes = 255,
    ) {}

    public function validate(string $attribute, mixed $value, Closure $fail): void
    {
        if (! is_string($value)) {
            $fail('The :attribute must be a string.');

            return;
        }

        if ($value === '/') {
            if (! $this->allowRoot) {
                $fail('The :attribute must not be the filesystem root.');
            }

            return;
        }

        if (
            ! str_starts_with($value, '/')
            || str_ends_with($value, '/')
            || str_contains($value, '//')
            || str_contains($value, '\\')
            || str_contains($value, '..')
            || preg_match('/[\x00-\x1f\x7f]/', $value) === 1
            || strlen($value) > $this->maxBytes
        ) {
            $fail('The :attribute must be an absolute path with no "..", no backslashes, no control characters, no duplicate slashes and no trailing slash.');

            return;
        }

        foreach (explode('/', substr($value, 1)) as $segment) {
            if ($segment === '' || $segment === '.' || $segment === '..' || strlen($segment) > $this->maxSegmentBytes) {
                $fail('The :attribute must not contain ".", ".." or segments longer than '.$this->maxSegmentBytes.' bytes.');

                return;
            }
        }
    }
}
