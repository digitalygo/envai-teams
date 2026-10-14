<?php

declare(strict_types=1);

namespace App\Services\ChatCron;

use Illuminate\Http\Client\ConnectionException;
use Illuminate\Support\Facades\Http;

final class CronServiceClient
{
    public function __construct(
        private readonly CronServiceSignature $signature,
        private readonly ?string $baseUrl,
        private readonly int $timeout,
    ) {}

    public static function fromConfig(): self
    {
        $baseUrl = config('envai.crons.gateway_url');

        return new self(
            CronServiceSignature::fromConfig(),
            is_string($baseUrl) ? $baseUrl : null,
            (int) config('envai.crons.http_timeout_seconds'),
        );
    }

    public function deliver(string $occurrenceId, string $leaseToken): CronDeliveryResult
    {
        $baseUrl = $this->validatedBaseUrl();

        if ($baseUrl === null || ! $this->signature->configured()) {
            return CronDeliveryResult::rejected(0);
        }

        $path = '/internal/v1/crons/occurrences/'.rawurlencode($occurrenceId).'/deliver';
        $body = json_encode(['lease_token' => $leaseToken], JSON_THROW_ON_ERROR);
        $headers = $this->signature->headers(
            CronServiceSignature::AUDIENCE_EXECUTION_PLANE,
            'POST',
            $path,
            $body,
        );

        try {
            $response = Http::withOptions(['allow_redirects' => false])
                ->timeout($this->timeout)
                ->connectTimeout(min(2, $this->timeout))
                ->withHeaders($headers)
                ->withBody($body, 'application/json')
                ->post($baseUrl.$path);
        } catch (ConnectionException) {
            return CronDeliveryResult::transient(0);
        }

        $status = $response->status();

        if ($status === 202) {
            $payload = $response->json();

            return CronDeliveryResult::accepted(is_array($payload) ? $payload : [], $status);
        }

        if ($status === 429 || $status >= 500) {
            return CronDeliveryResult::transient($status);
        }

        return CronDeliveryResult::rejected($status);
    }

    private function validatedBaseUrl(): ?string
    {
        if ($this->baseUrl === null || $this->baseUrl === '') {
            return null;
        }

        $parts = parse_url($this->baseUrl);

        if (! is_array($parts)) {
            return null;
        }

        $scheme = strtolower((string) ($parts['scheme'] ?? ''));
        $host = (string) ($parts['host'] ?? '');

        if (! in_array($scheme, ['http', 'https'], true) || $host === '') {
            return null;
        }

        if (isset($parts['user']) || isset($parts['pass']) || isset($parts['query']) || isset($parts['fragment'])) {
            return null;
        }

        $port = isset($parts['port']) ? ':'.$parts['port'] : '';
        $path = rtrim((string) ($parts['path'] ?? ''), '/');

        return $scheme.'://'.$host.$port.$path;
    }
}
