<?php

declare(strict_types=1);

namespace App\Auth;

use App\Models\ApiKey;
use App\Models\SigningKey;
use App\Services\Auth\JwtCodec;
use Illuminate\Http\Request;

final class ApiKeyGuard
{
    private const ALLOWED_CLAIMS = ['sub', 'jti', 'token_use', 'iss', 'aud', 'scopes', 'iat', 'exp'];

    public function __construct(
        private readonly JwtCodec $codec,
    ) {}

    public function __invoke(Request $request): ?ProjectKeyPrincipal
    {
        if (! $request->headers->has('Authorization')) {
            return null;
        }

        $token = $request->bearerToken();

        if ($token === null || $token === '') {
            return null;
        }

        return $this->verify($token);
    }

    public function verify(string $token): ?ProjectKeyPrincipal
    {
        $prefix = (string) config('envai.api_keys.token_prefix');

        if (! str_starts_with($token, $prefix) || strlen($token) < strlen($prefix) + 26 + 1) {
            return null;
        }

        $outerUlid = substr($token, strlen($prefix), 26);
        $jwt = substr($token, strlen($prefix) + 26);

        if (! $this->isValidUlid($outerUlid)) {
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

        if ($payload === null || array_diff(array_keys($payload), self::ALLOWED_CLAIMS) !== []) {
            return null;
        }

        $jti = $payload['jti'] ?? null;
        $sub = $payload['sub'] ?? null;
        $tokenUse = $payload['token_use'] ?? null;
        $issuer = $payload['iss'] ?? null;
        $audience = $payload['aud'] ?? null;
        $issuedAt = $payload['iat'] ?? null;
        $scopes = $payload['scopes'] ?? null;

        if (! is_string($jti) || ! is_string($sub) || ! is_string($tokenUse) || ! is_string($issuer) || ! is_string($audience) || ! is_int($issuedAt) || ! is_array($scopes)) {
            return null;
        }

        if ($issuedAt <= 0) {
            return null;
        }

        if ($tokenUse !== config('envai.api_keys.token_use')
            || $issuer !== config('envai.api_keys.issuer')
            || $audience !== config('envai.api_keys.audience')
            || ! str_starts_with($sub, 'prj_')
            || ! $this->isValidUlid(substr($sub, 4))
            || $jti !== 'key_'.$outerUlid) {
            return null;
        }

        if (! in_array((string) config('envai.api_keys.required_scope'), $scopes, true)) {
            return null;
        }

        if (isset($payload['exp']) && (! is_int($payload['exp']) || $payload['exp'] < time())) {
            return null;
        }

        $apiKey = ApiKey::query()
            ->whereKey($jti)
            ->where('project_id', $sub)
            ->where('kid', $header['kid'])
            ->first();

        if ($apiKey === null || $apiKey->revoked_at !== null) {
            return null;
        }

        if ($apiKey->expires_at !== null && $apiKey->expires_at->isPast()) {
            return null;
        }

        if (! is_string($apiKey->token_hash) || ! hash_equals($apiKey->token_hash, hash('sha256', $jwt))) {
            return null;
        }

        if ($apiKey->project === null || $apiKey->project->company === null) {
            return null;
        }

        return new ProjectKeyPrincipal($apiKey->project_id, (string) $apiKey->getKey());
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

        if (! is_array($header) || ! is_string($header['kid'] ?? null) || ! str_starts_with($header['kid'], 'sig_') || ($header['alg'] ?? null) !== 'EdDSA') {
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

    private function isValidUlid(string $value): bool
    {
        return strlen($value) === 26 && preg_match('/^[0-9A-HJKMNP-TV-Z]{26}$/', $value) === 1;
    }
}
