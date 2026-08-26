<?php

declare(strict_types=1);

use App\Services\Auth\JwtCodec;
use App\Services\Auth\SigningKeyEnvelope;

function signingKeyEnvelope(string $kekBase64): SigningKeyEnvelope
{
    return new SigningKeyEnvelope(app(JwtCodec::class), $kekBase64);
}

function ed25519PrivateKeyPem(): string
{
    return app(JwtCodec::class)->generateKeyPair()['private_key'];
}

describe('SigningKeyEnvelope', function (): void {
    it('round-trips a private key through wrap and unwrap', function (): void {
        $envelope = signingKeyEnvelope(base64_encode(str_repeat('k', 32)));
        $kid = 'sig_01ARZ3NDEKTSV4RRFFQ69G5FAV';
        $pem = ed25519PrivateKeyPem();

        $enveloped = $envelope->wrap($kid, $pem);

        expect($enveloped)->toBeJson();
        expect($envelope->unwrap($kid, $enveloped))->toBe($pem);
    });

    it('binds the envelope to the kid through the associated data', function (): void {
        $envelope = signingKeyEnvelope(base64_encode(str_repeat('k', 32)));
        $kid = 'sig_01ARZ3NDEKTSV4RRFFQ69G5FAV';
        $pem = ed25519PrivateKeyPem();

        $enveloped = $envelope->wrap($kid, $pem);

        expect(fn () => $envelope->unwrap('sig_01ARZ3NDEKTSV4RRFFQ69G5FBW', $enveloped))
            ->toThrow(RuntimeException::class);
    });

    it('uses a random nonce so two wraps of the same key differ', function (): void {
        $envelope = signingKeyEnvelope(base64_encode(str_repeat('k', 32)));
        $kid = 'sig_01ARZ3NDEKTSV4RRFFQ69G5FAV';
        $pem = ed25519PrivateKeyPem();

        expect($envelope->wrap($kid, $pem))->not->toBe($envelope->wrap($kid, $pem));
    });

    it('accepts a url-safe base64 KEK', function (): void {
        $urlSafeKek = rtrim(strtr(base64_encode(str_repeat('k', 32)), '+/', '-_'), '=');

        $envelope = signingKeyEnvelope($urlSafeKek);
        $kid = 'sig_01ARZ3NDEKTSV4RRFFQ69G5FAV';
        $pem = ed25519PrivateKeyPem();

        $enveloped = $envelope->wrap($kid, $pem);

        expect($envelope->unwrap($kid, $enveloped))->toBe($pem);
    });

    it('rejects a KEK that is not base64 of exactly 32 bytes', function (): void {
        expect(fn () => signingKeyEnvelope('not-base64'))
            ->toThrow(InvalidArgumentException::class, 'must be base64 of exactly 32 bytes');

        expect(fn () => signingKeyEnvelope(base64_encode('too-short')))
            ->toThrow(InvalidArgumentException::class, 'must be base64 of exactly 32 bytes');
    });

    it('returns null from config when the KEK is not configured', function (): void {
        config(['services.execution_kek' => null]);

        expect(SigningKeyEnvelope::fromConfig())->toBeNull();
    });

    it('builds from config when the KEK is configured', function (): void {
        $kek = base64_encode(str_repeat('k', 32));
        config(['services.execution_kek' => $kek]);

        $kid = 'sig_01ARZ3NDEKTSV4RRFFQ69G5FAV';
        $pem = ed25519PrivateKeyPem();

        $enveloped = SigningKeyEnvelope::fromConfig()?->wrap($kid, $pem);

        expect($enveloped)->toBeString();
        expect(signingKeyEnvelope($kek)->unwrap($kid, (string) $enveloped))->toBe($pem);
    });

    it('rejects a malformed envelope payload', function (): void {
        $envelope = signingKeyEnvelope(base64_encode(str_repeat('k', 32)));
        $kid = 'sig_01ARZ3NDEKTSV4RRFFQ69G5FAV';

        expect(fn () => $envelope->unwrap($kid, 'not-json'))
            ->toThrow(InvalidArgumentException::class, 'Unsupported signing key envelope');

        expect(fn () => $envelope->unwrap($kid, '{"v":99,"alg":"A256GCM","nonce":"AA","ct":"AA"}'))
            ->toThrow(InvalidArgumentException::class, 'Unsupported signing key envelope');

        expect(fn () => $envelope->unwrap($kid, '{"v":1,"alg":"A256GCM","nonce":"AA","ct":"AA"}'))
            ->toThrow(InvalidArgumentException::class, 'Malformed signing key envelope');
    });
});
