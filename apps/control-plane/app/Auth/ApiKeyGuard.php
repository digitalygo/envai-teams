<?php

declare(strict_types=1);

namespace App\Auth;

use App\Models\ApiKey;
use App\Models\SigningKey;
use App\Models\User;
use App\Services\Auth\JwtCodec;
use Illuminate\Http\Request;

final class ApiKeyGuard
{
    public function __construct(
        private readonly JwtCodec $codec,
    ) {}

    public function __invoke(Request $request): ?User
    {
        $token = $request->bearerToken();

        if ($token === null) {
            return null;
        }

        return $this->verify($token);
    }

    public function verify(string $token): ?User
    {
        $jwt = $this->extractJwt($token);

        if ($jwt === null) {
            return null;
        }

        $segments = explode('.', $jwt);

        if (count($segments) !== 3) {
            return null;
        }

        [$headerSegment, $payloadSegment, $signatureSegment] = $segments;
        $header = $this->decodeHeader($headerSegment);

        if ($header === null) {
            return null;
        }

        $signingKey = SigningKey::query()->find($header['kid']);

        if ($signingKey === null) {
            return null;
        }

        $signature = $this->codec->base64UrlDecode($signatureSegment);

        if ($signature === null) {
            return null;
        }

        if (! $this->codec->verify($headerSegment.'.'.$payloadSegment, $signature, $signingKey->public_key)) {
            return null;
        }

        $payload = $this->decodePayload($payloadSegment);

        if ($payload === null) {
            return null;
        }

        if (isset($payload['exp']) && $payload['exp'] < time()) {
            return null;
        }

        $jti = $payload['jti'] ?? null;
        $sub = $payload['sub'] ?? null;

        if (! is_string($jti) || ! is_string($sub)) {
            return null;
        }

        $apiKey = ApiKey::query()->where('id', $jti)->where('user_id', $sub)->first();

        if ($apiKey === null || $apiKey->revoked_at !== null) {
            return null;
        }

        if ($apiKey->expires_at !== null && $apiKey->expires_at->isPast()) {
            return null;
        }

        return User::query()->find($sub);
    }

    private function extractJwt(string $token): ?string
    {
        $prefix = (string) config('envai.api_keys.token_prefix');

        if (! str_starts_with($token, $prefix) || strlen($token) < strlen($prefix) + 26 + 1) {
            return null;
        }

        return substr($token, strlen($prefix) + 26);
    }

    /**
     * @return array<string, mixed>|null
     */
    private function decodeHeader(string $segment): ?array
    {
        $decoded = $this->codec->base64UrlDecode($segment);

        if ($decoded === null) {
            return null;
        }

        $header = json_decode($decoded, true);

        if (! is_array($header) || ! is_string($header['kid'] ?? null) || ($header['alg'] ?? null) !== 'EdDSA') {
            return null;
        }

        return $header;
    }

    /**
     * @return array<string, mixed>|null
     */
    private function decodePayload(string $segment): ?array
    {
        $decoded = $this->codec->base64UrlDecode($segment);

        if ($decoded === null) {
            return null;
        }

        $payload = json_decode($decoded, true);

        return is_array($payload) ? $payload : null;
    }
}
