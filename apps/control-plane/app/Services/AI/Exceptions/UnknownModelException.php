<?php

declare(strict_types=1);

namespace App\Services\AI\Exceptions;

use RuntimeException;

final class UnknownModelException extends RuntimeException
{
    public function __construct(string $model)
    {
        parent::__construct("Unknown model: {$model}");
    }
}
