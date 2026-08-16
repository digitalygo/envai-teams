<?php

declare(strict_types=1);

use App\Services\Auth\JwtCodec;

function jwtCodec(): JwtCodec
{
    return new JwtCodec;
}

describe('JwtCodec', function (): void {
    it('encodes base64url without padding', function (): void {
        $codec = jwtCodec();

        expect($codec->base64UrlEncode('hello'))->toBe('aGVsbG8');
        expect($codec->base64UrlEncode("\xfb\xff"))->toBe('-_8');
        expect($codec->base64UrlEncode('{"alg":"EdDSA"}'))->toBe('eyJhbGciOiJFZERTQSJ9');
    });

    it('decodes base64url segments', function (): void {
        $codec = jwtCodec();

        expect($codec->base64UrlDecode('aGVsbG8'))->toBe('hello');
        expect($codec->base64UrlDecode('-_8'))->toBe("\xfb\xff");
    });

    it('round-trips arbitrary binary through encode and decode', function (): void {
        $codec = jwtCodec();
        $raw = random_bytes(64);

        expect($codec->base64UrlDecode($codec->base64UrlEncode($raw)))->toBe($raw);
    });

    it('returns null for invalid base64url input', function (): void {
        $codec = jwtCodec();

        expect($codec->base64UrlDecode('!!!not-base64!!!'))->toBeNull();
        expect($codec->base64UrlDecode("\xff\xfe\xfd"))->toBeNull();
    });

    it('generates an Ed25519 key pair with PEM exports', function (): void {
        $codec = jwtCodec();

        $pair = $codec->generateKeyPair();

        expect($pair['private_key'])->toContain('BEGIN PRIVATE KEY');
        expect($pair['public_key'])->toContain('BEGIN PUBLIC KEY');
    });

    it('throws when openssl fails to create the key pair', function (): void {
        $codec = jwtCodec();

        expect(fn () => $codec->keyPairFromOpenssl(false))->toThrow(RuntimeException::class);
    });

    it('builds the key pair from an openssl key resource', function (): void {
        $codec = jwtCodec();
        $key = openssl_pkey_new(['private_key_type' => OPENSSL_KEYTYPE_ED25519]);

        $pair = $codec->keyPairFromOpenssl($key);

        expect($pair['private_key'])->toContain('BEGIN PRIVATE KEY');
        expect($pair['public_key'])->toContain('BEGIN PUBLIC KEY');
    });

    it('rejects empty exported parts when building a key pair', function (): void {
        $codec = jwtCodec();

        expect(fn () => $codec->pairFromParts('', ['key' => 'pub']))->toThrow(RuntimeException::class, 'Failed to export');
        expect(fn () => $codec->pairFromParts('pem', false))->toThrow(RuntimeException::class, 'Failed to extract');
        expect(fn () => $codec->pairFromParts('pem', []))->toThrow(RuntimeException::class, 'Failed to extract');
    });

    it('builds a pair from validated parts', function (): void {
        $codec = jwtCodec();

        $pair = $codec->pairFromParts('private-pem', ['key' => 'public-pem']);

        expect($pair)->toBe(['private_key' => 'private-pem', 'public_key' => 'public-pem']);
    });

    it('signs data producing a 64 byte Ed25519 signature that verifies', function (): void {
        $codec = jwtCodec();
        $pair = $codec->generateKeyPair();

        $signature = $codec->sign('header.payload', $pair['private_key']);

        expect(strlen($signature))->toBe(64);
        expect($codec->verify('header.payload', $signature, $pair['public_key']))->toBeTrue();
    });

    it('throws when signing with an invalid private key', function (): void {
        $codec = jwtCodec();

        expect(fn () => $codec->sign('data', 'not-a-private-key'))->toThrow(RuntimeException::class);
    });

    it('rejects a tampered signature', function (): void {
        $codec = jwtCodec();
        $pair = $codec->generateKeyPair();
        $signature = $codec->sign('header.payload', $pair['private_key']);
        $tampered = $signature;
        $tampered[0] = $tampered[0] === "\x00" ? "\x01" : "\x00";

        expect($codec->verify('header.payload', $tampered, $pair['public_key']))->toBeFalse();
        expect($codec->verify('header.payload', $signature, 'not-a-public-key'))->toBeFalse();
        expect($codec->verify('different.data', $signature, $pair['public_key']))->toBeFalse();
    });
});
