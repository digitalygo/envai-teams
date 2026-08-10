<?php

declare(strict_types=1);

namespace App\Services\AI\Exceptions;

use RuntimeException;

final class DuplicateModelCodeException extends RuntimeException
{
    public function __construct(string $model, string $existingProvider, string $conflictingProvider)
    {
        parent::__construct(
            "Duplicate model code '{$model}' registered by '{$conflictingProvider}', already owned by '{$existingProvider}'."
        );
    }
}
