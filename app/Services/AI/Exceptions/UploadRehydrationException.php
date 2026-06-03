<?php

declare(strict_types=1);

namespace App\Services\AI\Exceptions;

use RuntimeException;

final class UploadRehydrationException extends RuntimeException
{
    public function __construct(
        string $message,
        public readonly string $uploadId,
        public readonly string $reasonCode,
    ) {
        parent::__construct($message);
    }
}
