<?php

declare(strict_types=1);

namespace App\Rules;

use Closure;
use Illuminate\Contracts\Validation\ValidationRule;

final class WorkspaceFileContent implements ValidationRule
{
    private readonly int $maxBytes;

    private readonly int $maxLines;

    private readonly int $maxMemoryChars;

    public function __construct(
        private readonly bool $memoryFile = false,
        ?int $maxBytes = null,
        ?int $maxLines = null,
        ?int $maxMemoryChars = null,
    ) {
        $this->maxBytes = $maxBytes ?? (int) config('envai.fake_filesystem.limits.max_content_bytes', 10485760);
        $this->maxLines = $maxLines ?? (int) config('envai.fake_filesystem.limits.max_lines', 10000);
        $this->maxMemoryChars = $maxMemoryChars ?? (int) config('envai.fake_filesystem.limits.max_memory_chars', 24000);
    }

    public function validate(string $attribute, mixed $value, Closure $fail): void
    {
        if (! is_string($value)) {
            $fail('The :attribute must be a string.');

            return;
        }

        if ($value === '') {
            $fail('The :attribute must not be empty.');

            return;
        }

        if (! mb_check_encoding($value, 'UTF-8')) {
            $fail('The :attribute must be valid UTF-8.');

            return;
        }

        if (strlen($value) > $this->maxBytes) {
            $fail('The :attribute must not exceed '.$this->maxBytes.' bytes.');

            return;
        }

        $lines = substr_count($value, "\n") + (str_ends_with($value, "\n") ? 0 : 1);

        if ($lines > $this->maxLines) {
            $fail('The :attribute must not exceed '.$this->maxLines.' lines.');

            return;
        }

        if ($this->memoryFile && mb_strlen($value) > $this->maxMemoryChars) {
            $fail('The :attribute must not exceed '.$this->maxMemoryChars.' characters.');

            return;
        }
    }
}
