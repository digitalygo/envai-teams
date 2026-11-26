<?php

declare(strict_types=1);

namespace App\Services\Auth;

use App\Models\ApiKey;
use App\Models\SigningKey;
use Illuminate\Contracts\Encryption\Encrypter;
use Illuminate\Database\QueryException;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\DB;
use RuntimeException;

final class SigningKeyService
{
    public function __construct(
        private readonly Encrypter $encrypter,
        private readonly JwtCodec $codec,
    ) {}

    public function ensureActive(): SigningKey
    {
        return SigningKey::query()->where('is_active', true)->first() ?? $this->createActive();
    }

    public function rotate(): SigningKey
    {
        return DB::transaction(function (): SigningKey {
            $current = SigningKey::query()->where('is_active', true)->first();

            if ($current !== null) {
                $current->update(['is_active' => false]);
            }

            return $this->createActive();
        });
    }

    public function sign(ApiKey $apiKey, ?Carbon $expiresAt = null): string
    {
        if ($apiKey->project_id === null) {
            throw new RuntimeException('Cannot sign an API key without a project.');
        }

        $signingKey = $this->ensureActive();
        $header = ['alg' => 'EdDSA', 'kid' => $signingKey->id];
        $payload = [
            'sub' => $apiKey->project_id,
            'jti' => $apiKey->id,
            'token_use' => (string) config('envai.api_keys.token_use'),
            'iss' => (string) config('envai.api_keys.issuer'),
            'aud' => (string) config('envai.api_keys.audience'),
            'scopes' => $apiKey->scopes,
            'iat' => now()->getTimestamp(),
        ];

        if ($expiresAt !== null) {
            $payload['exp'] = $expiresAt->getTimestamp();
        }

        $signingInput = $this->codec->base64UrlEncode((string) json_encode($header, JSON_THROW_ON_ERROR))
            .'.'.$this->codec->base64UrlEncode((string) json_encode($payload, JSON_THROW_ON_ERROR));
        $signature = $this->codec->sign($signingInput, $this->encrypter->decryptString($signingKey->private_key));

        return $signingInput.'.'.$this->codec->base64UrlEncode($signature);
    }

    /**
     * @return list<array{kty: string, crv: string, x: string, kid: string, use: string, alg: string}>
     */
    public function jwks(): array
    {
        return SigningKey::query()
            ->orderBy('created_at')
            ->orderBy('id')
            ->get()
            ->map(fn (SigningKey $signingKey): array => [
                'kty' => 'OKP',
                'crv' => 'Ed25519',
                'x' => $this->publicKeyX($signingKey->public_key),
                'kid' => $signingKey->id,
                'use' => 'sig',
                'alg' => 'EdDSA',
            ])
            ->all();
    }

    private function createActive(): SigningKey
    {
        $pair = $this->codec->generateKeyPair();

        $signingKey = new SigningKey([
            'algorithm' => 'EdDSA',
            'public_key' => $pair['public_key'],
            'private_key' => $this->encrypter->encryptString($pair['private_key']),
            'is_active' => true,
            'activated_at' => now(),
        ]);
        $signingKey->setUniqueIds();

        if ($envelope = SigningKeyEnvelope::fromConfig()) {
            $signingKey->execution_private_key_envelope = $envelope->wrap($signingKey->id, $pair['private_key']);
        }

        try {
            DB::transaction(function () use ($signingKey): void {
                $signingKey->save();
            });
        } catch (QueryException $e) {
            return $this->recoverActiveAfterRace($e);
        }

        return $signingKey;
    }

    private function recoverActiveAfterRace(QueryException $e): SigningKey
    {
        if (! $this->isActiveUniqueViolation($e)) {
            throw $e;
        }

        $existing = SigningKey::query()->where('is_active', true)->first();

        if ($existing === null) {
            throw $e;
        }

        return $existing;
    }

    private function isActiveUniqueViolation(QueryException $e): bool
    {
        return ($e->errorInfo[0] ?? null) === '23505';
    }

    private function publicKeyX(string $publicKeyPem): string
    {
        $body = str_replace(["\r", "\n", ' '], '', (string) preg_replace('/-----[^-]+-----/', '', $publicKeyPem));
        $der = base64_decode($body, true);

        if ($der === false) {
            throw new RuntimeException('Invalid Ed25519 public key PEM.');
        }

        return $this->codec->base64UrlEncode(substr($der, -32));
    }
}
