<?php

declare(strict_types=1);

use App\Auth\ApiKeyGuard;
use App\Models\ApiKey;
use App\Models\SigningKey;
use App\Models\User;
use App\Services\Auth\ApiKeyService;
use App\Services\Auth\JwtCodec;
use App\Services\Auth\SigningKeyService;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Crypt;

function apiKeyGuard(): ApiKeyGuard
{
    return app(ApiKeyGuard::class);
}

function mintedTokenFor(User $user): string
{
    [, $token] = app(ApiKeyService::class)->create($user, 'guard token');

    return $token;
}

function decryptSigningKeyPrivate(SigningKey $signingKey): string
{
    return Crypt::decryptString($signingKey->private_key);
}

describe('ApiKeyGuard', function (): void {
    it('resolves the user for a valid token', function (): void {
        $user = User::factory()->create();
        $token = mintedTokenFor($user);

        $resolved = apiKeyGuard()->verify($token);

        expect($resolved)->not->toBeNull();
        expect($resolved->getKey())->toBe($user->getKey());
    });

    it('accepts tokens signed with a retired key and with the new key after rotation', function (): void {
        $user = User::factory()->create();
        $service = app(SigningKeyService::class);
        $retired = $service->ensureActive();
        $tokenA = mintedTokenFor($user);

        $service->rotate();
        $active = $service->ensureActive();
        $tokenB = mintedTokenFor($user);

        $kidOf = function (string $token): string {
            $header = json_decode((string) base64_decode(strtr(explode('.', substr($token, 35))[0], '-_', '+/'), true), true);

            return $header['kid'];
        };

        expect($retired->fresh()->is_active)->toBeFalse();
        expect($kidOf($tokenA))->toBe($retired->id);
        expect($kidOf($tokenB))->toBe($active->id);

        $resolvedA = apiKeyGuard()->verify($tokenA);
        $resolvedB = apiKeyGuard()->verify($tokenB);

        expect($resolvedA)->not->toBeNull();
        expect($resolvedA->getKey())->toBe($user->getKey());
        expect($resolvedB)->not->toBeNull();
        expect($resolvedB->getKey())->toBe($user->getKey());
    });

    it('resolves the user from the bearer header', function (): void {
        $user = User::factory()->create();
        $token = mintedTokenFor($user);
        $request = Request::create('/api/v1/api-keys', 'GET', [], [], [], ['HTTP_AUTHORIZATION' => "Bearer {$token}"]);

        $resolved = apiKeyGuard()($request);

        expect($resolved)->not->toBeNull();
        expect($resolved->getKey())->toBe($user->getKey());
    });

    it('returns null when no bearer token is present', function (): void {
        $request = Request::create('/api/v1/api-keys', 'GET');

        expect(apiKeyGuard()($request))->toBeNull();
    });

    it('returns null for a token without the envai prefix', function (): void {
        $user = User::factory()->create();
        $token = substr(mintedTokenFor($user), 9);

        expect(apiKeyGuard()->verify($token))->toBeNull();
    });

    it('returns null for a token that is too short', function (): void {
        expect(apiKeyGuard()->verify('envai_sk_short'))->toBeNull();
    });

    it('returns null for a jwt without three segments', function (): void {
        $token = 'envai_sk_'.str_repeat('a', 26).'header.payload';

        expect(apiKeyGuard()->verify($token))->toBeNull();
    });

    it('returns null when the header segment is not valid base64url', function (): void {
        $token = 'envai_sk_'.str_repeat('a', 26).'!!!.e30.c2ln';

        expect(apiKeyGuard()->verify($token))->toBeNull();
    });

    it('returns null when the header is not valid json', function (): void {
        $codec = app(JwtCodec::class);
        $jwt = $codec->base64UrlEncode('not-json').'.'.$codec->base64UrlEncode('{}').'.c2ln';

        expect(apiKeyGuard()->verify('envai_sk_'.str_repeat('a', 26).$jwt))->toBeNull();
    });

    it('returns null when the header misses the kid', function (): void {
        $codec = app(JwtCodec::class);
        $jwt = $codec->base64UrlEncode((string) json_encode(['alg' => 'EdDSA'])).'.'.$codec->base64UrlEncode('{}').'.c2ln';

        expect(apiKeyGuard()->verify('envai_sk_'.str_repeat('a', 26).$jwt))->toBeNull();
    });

    it('returns null when the header algorithm is not EdDSA', function (): void {
        $codec = app(JwtCodec::class);
        $jwt = $codec->base64UrlEncode((string) json_encode(['alg' => 'HS256', 'kid' => 'sig_01ARZ3NDEKTSV4RRFFQ69G5FAV'])).'.'.$codec->base64UrlEncode('{}').'.c2ln';

        expect(apiKeyGuard()->verify('envai_sk_'.str_repeat('a', 26).$jwt))->toBeNull();
    });

    it('returns null for an unknown kid', function (): void {
        app(SigningKeyService::class)->ensureActive();
        $codec = app(JwtCodec::class);
        $header = $codec->base64UrlEncode((string) json_encode(['alg' => 'EdDSA', 'kid' => 'sig_unknown']));
        $payload = $codec->base64UrlEncode((string) json_encode(['sub' => 'usr_x', 'jti' => 'key_x']));
        $jwt = $header.'.'.$payload.'.c2ln';

        expect(apiKeyGuard()->verify('envai_sk_'.str_repeat('a', 26).$jwt))->toBeNull();
    });

    it('returns null when the signature segment is not valid base64url', function (): void {
        $active = app(SigningKeyService::class)->ensureActive();
        $codec = app(JwtCodec::class);
        $header = $codec->base64UrlEncode((string) json_encode(['alg' => 'EdDSA', 'kid' => $active->id]));
        $payload = $codec->base64UrlEncode((string) json_encode(['sub' => 'usr_x', 'jti' => 'key_x']));
        $jwt = $header.'.'.$payload.'.!!!';

        expect(apiKeyGuard()->verify('envai_sk_'.str_repeat('a', 26).$jwt))->toBeNull();
    });

    it('returns null for a tampered signature', function (): void {
        $user = User::factory()->create();
        $token = mintedTokenFor($user);
        $jwt = substr($token, 35);
        $segments = explode('.', $jwt);
        $signature = base64_decode(strtr($segments[2], '-_', '+/'), true);
        $signature[0] = $signature[0] === "\x00" ? "\x01" : "\x00";
        $tamperedSignature = rtrim(strtr(base64_encode($signature), '+/', '-_'), '=');
        $tampered = 'envai_sk_'.str_repeat('a', 26).$segments[0].'.'.$segments[1].'.'.$tamperedSignature;

        expect(apiKeyGuard()->verify($tampered))->toBeNull();
    });

    it('returns null when the payload segment is not valid base64url', function (): void {
        $active = app(SigningKeyService::class)->ensureActive();
        $codec = app(JwtCodec::class);
        $header = $codec->base64UrlEncode((string) json_encode(['alg' => 'EdDSA', 'kid' => $active->id]));
        $payloadSegment = '!!!';
        $signature = $codec->sign($header.'.'.$payloadSegment, decryptSigningKeyPrivate($active));
        $jwt = $header.'.'.$payloadSegment.'.'.$codec->base64UrlEncode($signature);

        expect(apiKeyGuard()->verify('envai_sk_'.str_repeat('a', 26).$jwt))->toBeNull();
    });

    it('returns null when the payload is not valid json', function (): void {
        $active = app(SigningKeyService::class)->ensureActive();
        $codec = app(JwtCodec::class);
        $header = $codec->base64UrlEncode((string) json_encode(['alg' => 'EdDSA', 'kid' => $active->id]));
        $payloadSegment = $codec->base64UrlEncode('not-json');
        $signature = $codec->sign($header.'.'.$payloadSegment, decryptSigningKeyPrivate($active));
        $jwt = $header.'.'.$payloadSegment.'.'.$codec->base64UrlEncode($signature);

        expect(apiKeyGuard()->verify('envai_sk_'.str_repeat('a', 26).$jwt))->toBeNull();
    });

    it('returns null when the token is expired via the exp claim', function (): void {
        $user = User::factory()->create();
        $service = app(SigningKeyService::class);
        $codec = app(JwtCodec::class);
        $apiKey = new ApiKey([
            'scopes' => ['completions:write'],
        ]);
        $apiKey->id = 'key_01ARZ3NDEKTSV4RRFFQ69G5FAV';
        $apiKey->user_id = $user->getKey();
        $jwt = $service->sign($apiKey, now()->subMinute());
        $token = 'envai_sk_'.substr($apiKey->id, 4).$jwt;

        expect(apiKeyGuard()->verify($token))->toBeNull();
    });

    it('returns null when jti or sub are missing from the payload', function (): void {
        $active = app(SigningKeyService::class)->ensureActive();
        $codec = app(JwtCodec::class);
        $header = $codec->base64UrlEncode((string) json_encode(['alg' => 'EdDSA', 'kid' => $active->id]));
        $payload = $codec->base64UrlEncode((string) json_encode(['iat' => now()->getTimestamp()]));
        $signature = $codec->sign($header.'.'.$payload, decryptSigningKeyPrivate($active));
        $jwt = $header.'.'.$payload.'.'.$codec->base64UrlEncode($signature);

        expect(apiKeyGuard()->verify('envai_sk_'.str_repeat('a', 26).$jwt))->toBeNull();
    });

    it('returns null when no api key row matches the jti', function (): void {
        $user = User::factory()->create();
        $active = app(SigningKeyService::class)->ensureActive();
        $codec = app(JwtCodec::class);
        $header = $codec->base64UrlEncode((string) json_encode(['alg' => 'EdDSA', 'kid' => $active->id]));
        $payload = $codec->base64UrlEncode((string) json_encode([
            'sub' => $user->getKey(),
            'jti' => 'key_01ARZ3NDEKTSV4RRFFQ69G5FAV',
            'scopes' => ['completions:write'],
            'iat' => now()->getTimestamp(),
        ]));
        $signature = $codec->sign($header.'.'.$payload, decryptSigningKeyPrivate($active));
        $jwt = $header.'.'.$payload.'.'.$codec->base64UrlEncode($signature);

        expect(apiKeyGuard()->verify('envai_sk_'.str_repeat('a', 26).$jwt))->toBeNull();
    });

    it('returns null when the api key has been revoked', function (): void {
        $user = User::factory()->create();
        $token = mintedTokenFor($user);
        $jti = substr($token, 9, 26);
        $apiKey = ApiKey::query()->where('id', 'key_'.$jti)->firstOrFail();
        app(ApiKeyService::class)->revoke($apiKey);

        expect(apiKeyGuard()->verify($token))->toBeNull();
    });

    it('returns null when the api key row has expired', function (): void {
        $user = User::factory()->create();
        $service = app(SigningKeyService::class);
        $apiKey = ApiKey::factory()->create([
            'user_id' => $user->getKey(),
            'expires_at' => now()->subDay(),
        ]);
        $jwt = $service->sign($apiKey);
        $token = 'envai_sk_'.substr($apiKey->id, 4).$jwt;

        expect(apiKeyGuard()->verify($token))->toBeNull();
    });

    it('returns null when the user no longer exists', function (): void {
        $user = User::factory()->create();
        $token = mintedTokenFor($user);
        $user->delete();

        expect(apiKeyGuard()->verify($token))->toBeNull();
    });
});
