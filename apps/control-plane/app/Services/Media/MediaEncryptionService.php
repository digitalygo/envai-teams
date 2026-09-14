<?php

declare(strict_types=1);

namespace App\Services\Media;

use App\Services\Media\Data\EncryptedObject;
use App\Services\Media\Data\MediaEncryptionEnvelope;
use App\Services\Media\Exceptions\MediaEncryptionException;
use JsonException;

final class MediaEncryptionService
{
    private const CIPHER = 'aes-256-gcm';

    private const KEY_BYTES = 32;

    private const NONCE_BYTES = 12;

    private const TAG_BYTES = 16;

    public function generateKey(): string
    {
        return random_bytes(self::KEY_BYTES);
    }

    public function encryptString(string $plaintext, string $key, string $scopeId, string $identity): string
    {
        $key = $this->isolate($key);

        try {
            $this->assertKey($key);
            $nonce = random_bytes(self::NONCE_BYTES);
            $tag = '';
            $ciphertext = openssl_encrypt(
                $plaintext,
                self::CIPHER,
                $key,
                OPENSSL_RAW_DATA,
                $nonce,
                $tag,
                $this->additionalData(MediaEncryptionEnvelope::VERSION, $scopeId, $identity),
                self::TAG_BYTES,
            );

            if ($ciphertext === false) {
                throw new MediaEncryptionException('Media encryption failed.');
            }

            return base64_encode(chr(MediaEncryptionEnvelope::VERSION).$nonce.$tag.$ciphertext);
        } finally {
            $this->wipe($key);
        }
    }

    public function decryptString(string $envelope, string $key, string $scopeId, string $identity): string
    {
        $key = $this->isolate($key);

        try {
            $this->assertKey($key);
            [$version, $nonce, $tag, $ciphertext] = $this->unpack($envelope);
            $plaintext = openssl_decrypt(
                $ciphertext,
                self::CIPHER,
                $key,
                OPENSSL_RAW_DATA,
                $nonce,
                $tag,
                $this->additionalData($version, $scopeId, $identity),
            );

            if ($plaintext === false) {
                throw new MediaEncryptionException('Media decryption failed.');
            }

            return $plaintext;
        } finally {
            $this->wipe($key);
        }
    }

    public function encryptJson(array $payload, string $key, string $scopeId, string $identity): string
    {
        try {
            $encoded = json_encode($payload, JSON_THROW_ON_ERROR);
        } catch (JsonException $exception) {
            throw new MediaEncryptionException('Media JSON payload could not be encoded.', 0, $exception);
        }

        return $this->encryptString($encoded, $key, $scopeId, $identity);
    }

    public function decryptJson(string $envelope, string $key, string $scopeId, string $identity): array
    {
        $plaintext = $this->decryptString($envelope, $key, $scopeId, $identity);

        try {
            $decoded = json_decode($plaintext, true, 512, JSON_THROW_ON_ERROR);
        } catch (JsonException $exception) {
            throw new MediaEncryptionException('Media JSON payload could not be decoded.', 0, $exception);
        }

        if (! is_array($decoded)) {
            throw new MediaEncryptionException('Media JSON payload is not an object.');
        }

        return $decoded;
    }

    public function encryptObject(string $bytes, string $key, string $scopeId, string $identity): EncryptedObject
    {
        $key = $this->isolate($key);

        try {
            $this->assertKey($key);
            $nonce = random_bytes(self::NONCE_BYTES);
            $tag = '';
            $ciphertext = openssl_encrypt(
                $bytes,
                self::CIPHER,
                $key,
                OPENSSL_RAW_DATA,
                $nonce,
                $tag,
                $this->additionalData(MediaEncryptionEnvelope::VERSION, $scopeId, $identity),
                self::TAG_BYTES,
            );

            if ($ciphertext === false) {
                throw new MediaEncryptionException('Media encryption failed.');
            }

            return new EncryptedObject($ciphertext, new MediaEncryptionEnvelope(
                MediaEncryptionEnvelope::VERSION,
                MediaEncryptionEnvelope::ALGORITHM,
                base64_encode($nonce),
                base64_encode($tag),
            ));
        } finally {
            $this->wipe($key);
        }
    }

    public function decryptObject(EncryptedObject $object, string $key, string $scopeId, string $identity): string
    {
        $key = $this->isolate($key);

        try {
            $this->assertKey($key);
            $envelope = $object->envelope;
            $this->assertVersion($envelope->version);

            if ($envelope->algorithm !== MediaEncryptionEnvelope::ALGORITHM) {
                throw new MediaEncryptionException('Media encryption envelope algorithm is unsupported.');
            }

            $nonce = $this->decodeBase64($envelope->nonce, self::NONCE_BYTES, 'nonce');
            $tag = $this->decodeBase64($envelope->tag, self::TAG_BYTES, 'tag');
            $plaintext = openssl_decrypt(
                $object->ciphertext,
                self::CIPHER,
                $key,
                OPENSSL_RAW_DATA,
                $nonce,
                $tag,
                $this->additionalData($envelope->version, $scopeId, $identity),
            );

            if ($plaintext === false) {
                throw new MediaEncryptionException('Media decryption failed.');
            }

            return $plaintext;
        } finally {
            $this->wipe($key);
        }
    }

    public function wrapDataKey(string $dataKey, string $generationKey, string $scopeId, string $identity): string
    {
        $dataKey = $this->isolate($dataKey);

        try {
            $this->assertKey($dataKey, 'data key');

            return $this->encryptString($dataKey, $generationKey, $scopeId, $identity);
        } finally {
            $this->wipe($dataKey);
        }
    }

    public function unwrapDataKey(string $wrapped, string $generationKey, string $scopeId, string $identity): string
    {
        $dataKey = $this->decryptString($wrapped, $generationKey, $scopeId, $identity);

        if (strlen($dataKey) !== self::KEY_BYTES) {
            throw new MediaEncryptionException('Media data key has an invalid size.');
        }

        return $dataKey;
    }

    private function unpack(string $envelope): array
    {
        $decoded = base64_decode($envelope, true);

        if ($decoded === false || strlen($decoded) < 1 + self::NONCE_BYTES + self::TAG_BYTES) {
            throw new MediaEncryptionException('Media encryption envelope is malformed.');
        }

        $version = ord($decoded[0]);
        $this->assertVersion($version);

        return [
            $version,
            substr($decoded, 1, self::NONCE_BYTES),
            substr($decoded, 1 + self::NONCE_BYTES, self::TAG_BYTES),
            substr($decoded, 1 + self::NONCE_BYTES + self::TAG_BYTES),
        ];
    }

    private function additionalData(int $version, string $scopeId, string $identity): string
    {
        if ($scopeId === '' || $identity === '') {
            throw new MediaEncryptionException('Media encryption scope and identity are required.');
        }

        return pack('N', $version)
            .pack('N', strlen($scopeId)).$scopeId
            .pack('N', strlen($identity)).$identity;
    }

    private function decodeBase64(string $value, int $expectedBytes, string $label): string
    {
        $decoded = base64_decode($value, true);

        if ($decoded === false || strlen($decoded) !== $expectedBytes) {
            throw new MediaEncryptionException("Media encryption envelope {$label} is malformed.");
        }

        return $decoded;
    }

    private function assertVersion(int $version): void
    {
        if ($version !== MediaEncryptionEnvelope::VERSION) {
            throw new MediaEncryptionException('Media encryption envelope version is unsupported.');
        }
    }

    private function assertKey(string $key, string $label = 'key'): void
    {
        if (strlen($key) !== self::KEY_BYTES) {
            throw new MediaEncryptionException("Media {$label} material has an invalid size.");
        }
    }

    private function isolate(string $secret): string
    {
        return str_repeat($secret, 1);
    }

    private function wipe(string $value): void
    {
        if (function_exists('sodium_memzero')) {
            sodium_memzero($value);
        }
    }
}
