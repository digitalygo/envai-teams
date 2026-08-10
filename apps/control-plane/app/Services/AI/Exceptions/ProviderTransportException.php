<?php

declare(strict_types=1);

namespace App\Services\AI\Exceptions;

use RuntimeException;

final class ProviderTransportException extends RuntimeException
{
    /**
     * @param  array<string, mixed>  $meta
     */
    public function __construct(
        string $message = 'Provider transport error.',
        public readonly array $meta = [],
    ) {
        parent::__construct($message);
    }
}
