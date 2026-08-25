<?php

declare(strict_types=1);

namespace App\Services\Auth;

use InvalidArgumentException;
use JsonException;
use RuntimeException;

/**
 * Wraps and unwraps signing key private keys for the execution plane.
 *
 * Frozen envelope format:
 * {"v":1,"alg":"A256GCM","nonce":"<b64url 12 bytes>","ct":"<b64url ciphertext||tag 16 bytes>"}
 *
 * The cipher is AES-256-GCM with a key of 32 bytes decoded from base64
 * (standard or url-safe) supplied via EXECUTION_SIGNING_KEK. The associated
 * data is the raw kid string bytes and the plaintext is the PKCS#8 PEM
 * private key, identical to the decrypted content of signing_keys.private_key.
 */
final class SigningKeyEnvelope
{
    public const VERSION = 1;

    public const ALGORITHM = 'A256GCM';

    private const NONCE_BYTES = 12;

    private const TAG_BYTES = 16;

    private const KEY_BYTES = 32;

    private readonly string $key;

    public function __construct(private readonly JwtCodec $codec, string $kekBase64)
    {
        $decoded = base64_decode($kekBase64, true);

        if ($decoded === false) {
            $decoded = $this->codec->base64UrlDecode($kekBase64);
        }

        if ($decoded === null || strlen($decoded) !== self::KEY_BYTES) {
            throw new InvalidArgumentException('EXECUTION_SIGNING_KEK must be base64 of exactly 32 bytes.');
        }

        $this->key = $decoded;
    }

    public static function fromConfig(): ?self
    {
        $kekBase64 = (string) config('services.execution_kek');

        if ($kekBase64 === '') {
            return null;
        }

        return new self(app(JwtCodec::class), $kekBase64);
    }

    public function wrap(string $kid, string $privateKeyPem): string
    {
        $nonce = random_bytes(self::NONCE_BYTES);
        $tag = '';
        $ciphertext = openssl_encrypt($privateKeyPem, 'aes-256-gcm', $this->key, OPENSSL_RAW_DATA, $nonce, $tag, $kid, self::TAG_BYTES);

        if ($ciphertext === false) {
            throw new RuntimeException('Failed to wrap the signing key envelope.');
        }

        return (string) json_encode([
            'v' => self::VERSION,
            'alg' => self::ALGORITHM,
            'nonce' => $this->codec->base64UrlEncode($nonce),
            'ct' => $this->codec->base64UrlEncode($ciphertext.$tag),
        ], JSON_THROW_ON_ERROR);
    }

    public function unwrap(string $kid, string $envelope): string
    {
        try {
            $payload = json_decode($envelope, true, 512, JSON_THROW_ON_ERROR);
        } catch (JsonException) {
            throw new InvalidArgumentException('Unsupported signing key envelope.');
        }

        if (! is_array($payload)
            || ($payload['v'] ?? null) !== self::VERSION
            || ($payload['alg'] ?? null) !== self::ALGORITHM
            || ! is_string($payload['nonce'] ?? null)
            || ! is_string($payload['ct'] ?? null)
        ) {
            throw new InvalidArgumentException('Unsupported signing key envelope.');
        }

        $nonce = $this->codec->base64UrlDecode($payload['nonce']);
        $blob = $this->codec->base64UrlDecode($payload['ct']);

        if ($nonce === null || $blob === null || strlen($nonce) !== self::NONCE_BYTES || strlen($blob) <= self::TAG_BYTES) {
            throw new InvalidArgumentException('Malformed signing key envelope.');
        }

        $ciphertext = substr($blob, 0, -self::TAG_BYTES);
        $tag = substr($blob, -self::TAG_BYTES);
        $plaintext = openssl_decrypt($ciphertext, 'aes-256-gcm', $this->key, OPENSSL_RAW_DATA, $nonce, $tag, $kid);

        if ($plaintext === false) {
            throw new RuntimeException('Failed to unwrap the signing key envelope.');
        }

        return $plaintext;
    }
}
