<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Models\SigningKey;
use App\Services\Auth\SigningKeyEnvelope;
use Illuminate\Console\Command;
use Illuminate\Contracts\Encryption\Encrypter;
use InvalidArgumentException;

/**
 * Wraps signing key private keys into the execution plane envelope.
 *
 * Frozen envelope format:
 * {"v":1,"alg":"A256GCM","nonce":"<b64url 12 bytes>","ct":"<b64url ciphertext||tag 16 bytes>"}
 *
 * AES-256-GCM with a key of 32 bytes decoded from base64 (standard or
 * url-safe) from EXECUTION_SIGNING_KEK; associated data is the kid string
 * bytes; plaintext is the PKCS#8 PEM private key (the decrypted content of
 * signing_keys.private_key). Idempotent: rows that already carry an envelope
 * are skipped unless --force is given.
 */
final class RewrapSigningKeys extends Command
{
    protected $signature = 'envai:rewrap-signing-keys {--force : Recreate envelopes even when one is already stored}';

    protected $description = 'Wrap signing key private keys into the execution plane envelope.';

    public function handle(Encrypter $encrypter): int
    {
        try {
            $envelope = SigningKeyEnvelope::fromConfig();
        } catch (InvalidArgumentException $e) {
            $this->error($e->getMessage());

            return self::FAILURE;
        }

        if ($envelope === null) {
            $this->error('EXECUTION_SIGNING_KEK is not configured. Set services.execution_kek to base64 of a 32-byte key.');

            return self::FAILURE;
        }

        $query = SigningKey::query();

        if (! $this->option('force')) {
            $query->whereNull('execution_private_key_envelope');
        }

        $rewrapped = 0;

        foreach ($query->cursor() as $signingKey) {
            $signingKey->execution_private_key_envelope = $envelope->wrap(
                $signingKey->id,
                $encrypter->decryptString($signingKey->private_key),
            );
            $signingKey->save();
            $rewrapped++;
        }

        $this->info("Rewrapped {$rewrapped} signing key envelope(s).");

        return self::SUCCESS;
    }
}
