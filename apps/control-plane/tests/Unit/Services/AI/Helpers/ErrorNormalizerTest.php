<?php

declare(strict_types=1);

use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Exceptions\ProviderTransportException;
use App\Services\AI\Helpers\ErrorNormalizer;

describe('ErrorNormalizer', function (): void {
    it('preserves HTTP 429 quota error_type credit_balance_exhausted vs rate_limit_exceeded while stripping unsafe meta', function (string $errorType): void {
        $exception = new ProviderResponseException(
            message: 'Provider returned status 429',
            statusCode: 429,
            meta: [
                'error_type' => $errorType,
                'error_hash' => hash('sha256', 'raw upstream body'),
                'raw_response' => ['secret' => 'sk-should-never-leak'],
                'prompt' => 'sensitive user prompt',
            ],
        );

        $normalized = ErrorNormalizer::fromException($exception);

        expect($normalized->code)->toBe('provider_429');
        expect($normalized->message)->toBe('Provider rate limit exceeded.');
        expect($normalized->meta)->toBe([
            'http_status' => 429,
            'error_hash' => hash('sha256', 'raw upstream body'),
            'error_type' => $errorType,
        ]);
        expect($normalized->meta)->not->toHaveKey('raw_response');
        expect($normalized->meta)->not->toHaveKey('prompt');
    })->with([
        'credit balance exhausted' => ['credit_balance_exhausted'],
        'normal rate limit exceeded' => ['rate_limit_exceeded'],
    ]);

    it('normalizes transport exceptions with allowlisted meta only', function (): void {
        $exception = new ProviderTransportException(
            message: 'Connection timed out',
            meta: [
                'error_code' => 'replicate_transport_error',
                'error_hash' => hash('sha256', 'Connection timed out'),
                'raw_body' => 'sensitive',
            ],
        );

        $normalized = ErrorNormalizer::fromException($exception);

        expect($normalized->code)->toBe('provider_transport_error');
        expect($normalized->message)->toBe('Provider transport error occurred.');
        expect($normalized->meta)->toBe([
            'error_code' => 'replicate_transport_error',
            'error_hash' => hash('sha256', 'Connection timed out'),
        ]);
    });
});
