<?php

declare(strict_types=1);

namespace App\Services\AI\Exceptions;

use RuntimeException;

final class ProviderResponseException extends RuntimeException
{
    /**
     * @param  array<string, mixed>  $meta
     */
    public function __construct(
        string $message = 'Provider returned an error response.',
        public readonly int $statusCode = 0,
        public readonly array $meta = [],
        public readonly ?array $priceObservation = null,
        public readonly bool $priceEvidenceRejected = false,
    ) {
        parent::__construct($message);
    }
}
