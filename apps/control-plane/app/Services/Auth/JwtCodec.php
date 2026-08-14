<?php

declare(strict_types=1);

namespace App\Services\Auth;

use OpenSSLAsymmetricKey;
use RuntimeException;

final class JwtCodec
{
    public function base64UrlEncode(string $data): string
    {
        return rtrim(strtr(base64_encode($data), '+/', '-_'), '=');
    }

    public function base64UrlDecode(string $data): ?string
    {
        $decoded = base64_decode(strtr($data, '-_', '+/'), true);

        return $decoded === false ? null : $decoded;
    }

    /**
     * @return array{private_key: string, public_key: string}
     */
    public function generateKeyPair(): array
    {
        return $this->keyPairFromOpenssl(openssl_pkey_new(['private_key_type' => OPENSSL_KEYTYPE_ED25519]));
    }

    /**
     * @return array{private_key: string, public_key: string}
     */
    public function keyPairFromOpenssl(OpenSSLAsymmetricKey|false $key): array
    {
        if ($key === false) {
            throw new RuntimeException('Failed to generate the Ed25519 key pair.');
        }

        @openssl_pkey_export($key, $privatePem);
        $details = openssl_pkey_get_details($key);

        return $this->pairFromParts((string) $privatePem, $details);
    }

    /**
     * @return array{private_key: string, public_key: string}
     */
    public function pairFromParts(string $privatePem, array|false $details): array
    {
        if ($privatePem === '') {
            throw new RuntimeException('Failed to export the Ed25519 private key.');
        }

        if (! is_array($details) || ! isset($details['key'])) {
            throw new RuntimeException('Failed to extract the Ed25519 public key.');
        }

        return [
            'private_key' => $privatePem,
            'public_key' => $details['key'],
        ];
    }

    public function sign(string $data, string $privateKeyPem): string
    {
        @openssl_sign($data, $signature, $privateKeyPem, 0);

        if (! is_string($signature) || $signature === '') {
            throw new RuntimeException('Failed to sign data with the Ed25519 private key.');
        }

        return $signature;
    }

    public function verify(string $data, string $signature, string $publicKeyPem): bool
    {
        return @openssl_verify($data, $signature, $publicKeyPem, 0) === 1;
    }
}
