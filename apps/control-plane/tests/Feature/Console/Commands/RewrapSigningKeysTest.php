<?php

declare(strict_types=1);

use App\Models\SigningKey;
use App\Services\Auth\JwtCodec;
use App\Services\Auth\SigningKeyEnvelope;
use Illuminate\Support\Facades\Crypt;

function signingKeyKek(): string
{
    return base64_encode(str_repeat('k', 32));
}

function encryptedPrivateKeyPem(): string
{
    return Crypt::encryptString(app(JwtCodec::class)->generateKeyPair()['private_key']);
}

describe('envai:rewrap-signing-keys', function (): void {
    it('wraps signing keys that lack an envelope', function (): void {
        config(['services.execution_kek' => signingKeyKek()]);
        $signingKey = SigningKey::factory()->create([
            'private_key' => encryptedPrivateKeyPem(),
        ]);

        $this->artisan('envai:rewrap-signing-keys')
            ->assertSuccessful()
            ->expectsOutputToContain('Rewrapped 1 signing key envelope(s).');

        $fresh = $signingKey->fresh();
        expect($fresh->execution_private_key_envelope)->not->toBeNull();

        $envelope = new SigningKeyEnvelope(app(JwtCodec::class), signingKeyKek());
        expect($envelope->unwrap($fresh->id, $fresh->execution_private_key_envelope))
            ->toBe(Crypt::decryptString($fresh->private_key));
    });

    it('is idempotent and skips keys that already have an envelope', function (): void {
        config(['services.execution_kek' => signingKeyKek()]);
        $signingKey = SigningKey::factory()->create([
            'private_key' => encryptedPrivateKeyPem(),
        ]);

        $this->artisan('envai:rewrap-signing-keys')->assertSuccessful();
        $first = $signingKey->fresh()->execution_private_key_envelope;
        expect($first)->not->toBeNull();

        $this->artisan('envai:rewrap-signing-keys')
            ->assertSuccessful()
            ->expectsOutputToContain('Rewrapped 0 signing key envelope(s).');

        expect($signingKey->fresh()->execution_private_key_envelope)->toBe($first);
    });

    it('rewraps existing envelopes with --force', function (): void {
        config(['services.execution_kek' => signingKeyKek()]);
        $signingKey = SigningKey::factory()->create([
            'private_key' => encryptedPrivateKeyPem(),
        ]);

        $this->artisan('envai:rewrap-signing-keys')->assertSuccessful();
        $first = $signingKey->fresh()->execution_private_key_envelope;

        $this->artisan('envai:rewrap-signing-keys --force')
            ->assertSuccessful()
            ->expectsOutputToContain('Rewrapped 1 signing key envelope(s).');

        expect($signingKey->fresh()->execution_private_key_envelope)->not->toBe($first);
    });

    it('fails with a clear error when the KEK is not configured', function (): void {
        config(['services.execution_kek' => null]);
        SigningKey::factory()->create();

        $this->artisan('envai:rewrap-signing-keys')
            ->assertFailed()
            ->expectsOutputToContain('EXECUTION_SIGNING_KEK is not configured');
    });

    it('fails with a clear error when the KEK is not 32 bytes', function (): void {
        config(['services.execution_kek' => base64_encode('too-short')]);

        $this->artisan('envai:rewrap-signing-keys')
            ->assertFailed()
            ->expectsOutputToContain('must be base64 of exactly 32 bytes');
    });
});
