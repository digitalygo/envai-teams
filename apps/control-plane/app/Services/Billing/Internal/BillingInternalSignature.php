<?php

declare(strict_types=1);

namespace App\Services\Billing\Internal;

use App\Services\Billing\BillingException;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\Cache;
use Throwable;

final class BillingInternalSignature
{
    public const string AUDIENCE = 'envai-billing';

    public const string HEADER_AUDIENCE = 'X-Envai-Billing-Audience';

    public const string HEADER_TIMESTAMP = 'X-Envai-Billing-Timestamp';

    public const string HEADER_NONCE = 'X-Envai-Billing-Nonce';

    public const string HEADER_SIGNATURE = 'X-Envai-Billing-Signature';

    public function __construct(private readonly ?string $secret = null) {}

    public static function fromConfig(): self
    {
        $secret = config('billing.internal_channel.secret');

        return new self(is_string($secret) ? $secret : null);
    }

    public function configured(): bool
    {
        $secret = $this->resolvedSecret();

        return is_string($secret)
            && strlen($secret) >= 32
            && preg_match('/^[\x00-\x7F]+$/D', $secret) === 1
            && preg_match('/\S/', $secret) === 1;
    }

    public function headers(string $method, string $path, string $body, ?CarbonImmutable $at = null): array
    {
        if (! $this->configured()) {
            throw new BillingException('billing_service_unavailable', 503);
        }

        $timestamp = (string) ($at ?? CarbonImmutable::now('UTC'))->getTimestamp();
        $nonce = bin2hex(random_bytes(16));

        return [
            self::HEADER_AUDIENCE => self::AUDIENCE,
            self::HEADER_TIMESTAMP => $timestamp,
            self::HEADER_NONCE => $nonce,
            self::HEADER_SIGNATURE => $this->signature(self::AUDIENCE, $timestamp, $nonce, $method, $path, $body),
        ];
    }

    public function verify(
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
            throw new BillingException('billing_service_unavailable', 503);
        }

        if ($audience !== self::AUDIENCE
            || $timestamp === null
            || $nonce === null
            || $signature === null
            || preg_match('/^\d{1,12}$/D', $timestamp) !== 1
            || preg_match('/^[0-9a-f]{32}$/D', $nonce) !== 1
            || str_contains($path, '?')
            || str_contains($path, '#')
            || str_contains($path, '@')) {
            throw new BillingException('billing_internal_signature_invalid', 401);
        }

        $skew = (int) config('billing.internal_channel.timestamp_skew_seconds', 60);
        $reference = ($at ?? CarbonImmutable::now('UTC'))->getTimestamp();

        if (abs($reference - (int) $timestamp) > $skew) {
            throw new BillingException('billing_internal_signature_invalid', 401);
        }

        $expected = $this->signature($audience, $timestamp, $nonce, $method, $path, $body);

        if (! hash_equals($expected, $signature)) {
            throw new BillingException('billing_internal_signature_invalid', 401);
        }

        $driver = (string) config('cache.default');

        if ($driver === 'array' && ! app()->environment('testing')) {
            throw new BillingException('billing_replay_store_unavailable', 503);
        }

        if (! in_array($driver, ['array', 'database', 'memcached', 'redis'], true)) {
            throw new BillingException('billing_replay_store_unavailable', 503);
        }

        try {
            $stored = Cache::add(
                $this->nonceKey($nonce),
                '1',
                (int) config('billing.internal_channel.nonce_ttl_seconds', 120),
            );
        } catch (Throwable) {
            throw new BillingException('billing_replay_store_unavailable', 503);
        }

        if (! $stored) {
            throw new BillingException('billing_internal_replay_detected', 409);
        }
    }

    public function signature(string $audience, string $timestamp, string $nonce, string $method, string $path, string $body): string
    {
        return hash_hmac('sha256', $this->canonical($audience, $timestamp, $nonce, $method, $path, $body), (string) $this->resolvedSecret());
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

    private function resolvedSecret(): ?string
    {
        if (is_string($this->secret)) {
            return $this->secret;
        }

        $secret = config('billing.internal_channel.secret');

        return is_string($secret) ? $secret : null;
    }

    private function nonceKey(string $nonce): string
    {
        return 'envai:billing:internal:nonce:'.hash('sha256', $nonce);
    }
}
