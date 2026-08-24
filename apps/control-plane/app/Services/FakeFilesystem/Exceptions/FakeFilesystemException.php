<?php

declare(strict_types=1);

namespace App\Services\FakeFilesystem\Exceptions;

use RuntimeException;
use Throwable;

final class FakeFilesystemException extends RuntimeException
{
    public function __construct(
        string $message,
        private readonly FakeFilesystemFailure $failure,
        ?Throwable $previous = null,
    ) {
        parent::__construct($message, 0, $previous);
    }

    public function failure(): FakeFilesystemFailure
    {
        return $this->failure;
    }
}
