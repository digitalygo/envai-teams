<?php

declare(strict_types=1);

namespace App\Services\AI\Exceptions;

use RuntimeException;

final class ProviderConfigurationException extends RuntimeException
{
    public function __construct(
        public readonly string $provider,
        public readonly array $issues,
    ) {
        parent::__construct('Image generation is temporarily unavailable because its provider is not configured.');
    }

    public function errorCode(): string
    {
        return 'provider_configuration_error';
    }
}
