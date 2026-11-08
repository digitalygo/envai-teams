<?php

declare(strict_types=1);

namespace App\Services\Cleanup;

use RuntimeException;

final class CleanupException extends RuntimeException
{
    public function __construct(public readonly string $errorCode)
    {
        parent::__construct($errorCode);
    }
}
