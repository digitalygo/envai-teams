<?php

declare(strict_types=1);

namespace App\Services\ChatCron;

use App\Exceptions\CronApiException;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\Cache;

final class CronServiceSignature
{
    public const string AUDIENCE_CONTROL_PLANE = 'control-plane';

    public const string AUDIENCE_EXECUTION_PLANE = 'execution-plane';

    public const string HEADER_AUDIENCE = 'X-Envai-Cron-Audience';

    public const string HEADER_TIMESTAMP = 'X-Envai-Cron-Timestamp';

    public const string HEADER_NONCE = 'X-Envai-Cron-Nonce';

    public const string HEADER_SIGNATURE = 'X-Envai-Cron-Signature';

    public function __construct(
        private readonly ?string $secret,
    ) {}

    public static function fromConfig(): self
    {
        $secret = config('envai.crons.service_secret');

        return new self(is_string($secret) ? $secret : null);
    }

    public function configured(): bool
    {
        return is_string($this->secret)
            && strlen($this->secret) >= 32
            && preg_match('/^[\x00-\x7F]+$/D', $this->secret) === 1
            && preg_match('/\S/', $this->secret) === 1;
    }

    public function headers(string $audience, string $method, string $path, string $body, ?CarbonImmutable $at = null): array
    {
        if (! $this->configured()) {
            throw CronApiException::serviceUnavailable();
        }

        $timestamp = (string) ($at ?? CarbonImmutable::now())->getTimestamp();
        $nonce = bin2hex(random_bytes(16));

        return [
            self::HEADER_AUDIENCE => $audience,
            self::HEADER_TIMESTAMP => $timestamp,
            self::HEADER_NONCE => $nonce,
            self::HEADER_SIGNATURE => $this->signature($audience, $timestamp, $nonce, $method, $path, $body),
        ];
    }

    public function verify(
        string $expectedAudience,
        string $method,
        string $path,
        string $body,
        ?string $audience,
        ?string $timestamp,
        ?string $nonce,
        ?string $signature,
        ?CarbonImmutable $at = null,
    ): void {
        if (! $this->configured()) {
            throw CronApiException::serviceUnavailable();
        }

        if ($audience === null || $timestamp === null || $nonce === null || $signature === null) {
            throw CronApiException::invalidSignature();
        }

        if (! hash_equals($expectedAudience, $audience)) {
            throw CronApiException::invalidSignature();
        }

        if (preg_match('/^\d{1,12}$/', $timestamp) !== 1) {
            throw CronApiException::invalidSignature();
        }

        if (preg_match('/^[0-9a-f]{32}$/', $nonce) !== 1) {
            throw CronApiException::invalidSignature();
        }

        if (str_contains($path, '?') || str_contains($path, '#') || str_contains($path, '@')) {
            throw CronApiException::invalidRequest();
        }

        $reference = ($at ?? CarbonImmutable::now())->getTimestamp();
        $skew = (int) config('envai.crons.signature_skew_seconds');

        if (abs($reference - (int) $timestamp) > $skew) {
            throw CronApiException::invalidSignature();
        }

        $expected = $this->signature($audience, $timestamp, $nonce, $method, $path, $body);

        if (! hash_equals($expected, $signature)) {
            throw CronApiException::invalidSignature();
        }

        if (! Cache::add($this->nonceKey($audience, $nonce), '1', (int) config('envai.crons.nonce_ttl_seconds'))) {
            throw CronApiException::replayDetected();
        }
    }

    public function signature(string $audience, string $timestamp, string $nonce, string $method, string $path, string $body): string
    {
        return hash_hmac('sha256', $this->canonical($audience, $timestamp, $nonce, $method, $path, $body), (string) $this->secret);
    }

    public function canonical(string $audience, string $timestamp, string $nonce, string $method, string $path, string $body): string
    {
        return implode("\n", [
            $audience,
            $timestamp,
            $nonce,
            strtoupper($method),
            $path,
            hash('sha256', $body),
        ]);
    }

    private function nonceKey(string $audience, string $nonce): string
    {
        return 'envai:cron-service:nonce:'.hash('sha256', $audience.':'.$nonce);
    }
}
