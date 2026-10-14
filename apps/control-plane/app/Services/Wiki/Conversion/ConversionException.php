<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

use RuntimeException;

final class ConversionException extends RuntimeException
{
    public function __construct(public readonly string $reason, public readonly bool $recoverable = false, public readonly array $providerEvidence = [])
    {
        parent::__construct($reason);
    }
}
