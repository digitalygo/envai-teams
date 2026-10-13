<?php

declare(strict_types=1);

namespace App\Services\Wiki;

use App\Models\SigningKey;
use App\Services\Auth\JwtCodec;
use App\Services\Auth\SigningKeyService;
use Illuminate\Contracts\Encryption\Encrypter;

final class WebhookSigner
{
    public function __construct(private JwtCodec $codec, private Encrypter $encrypter, private SigningKeyService $keys) {}

    public function headers(string $eventId, string $body, int $timestamp): array
    {
        $key = SigningKey::query()->where('is_active', true)->first();
        if ($key === null) {
            throw new WikiException('webhook_signing_key_unavailable', 503);
        }
        $input = self::signingInput($key->id, $eventId, $timestamp, $body);
        $signature = $this->codec->sign($input, $this->encrypter->decryptString($key->private_key));

        return ['Envai-Webhook-Id' => $eventId, 'Envai-Webhook-Timestamp' => (string) $timestamp, 'Envai-Webhook-Key-Id' => $key->id, 'Envai-Webhook-Signature' => $this->codec->base64UrlEncode($signature)];
    }

    public static function signingInput(string $keyId, string $eventId, int $timestamp, string $body): string
    {
        return "envai-webhook-v1\n".$keyId."\n".$eventId."\n".$timestamp."\n".hash('sha256', $body);
    }

    public function jwks(): array
    {
        return ['keys' => $this->keys->jwks()];
    }
}
