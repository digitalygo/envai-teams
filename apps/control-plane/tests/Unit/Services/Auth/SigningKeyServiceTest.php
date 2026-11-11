<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\SigningKey;
use App\Services\Auth\JwtCodec;
use App\Services\Auth\SigningKeyEnvelope;
use App\Services\Auth\SigningKeyService;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\Crypt;

function signingKeyService(): SigningKeyService
{
    return app(SigningKeyService::class);
}

function queryExceptionWithSqlState(string $sqlState): QueryException
{
    $pdoException = new PDOException('simulated database error');
    $pdoException->errorInfo = [$sqlState, 0, 'simulated database error'];

    return new QueryException('pgsql', 'insert into "signing_keys" ...', [], $pdoException);
}

function decodeJwtSegment(string $segment): array
{
    $json = base64_decode(strtr($segment, '-_', '+/'), true);

    return json_decode((string) $json, true);
}

describe('SigningKeyService', function (): void {
    it('creates an active signing key when none exists', function (): void {
        $service = signingKeyService();

        $signingKey = $service->ensureActive();

        expect($signingKey->id)->toStartWith('sig_');
        expect($signingKey->algorithm)->toBe('EdDSA');
        expect($signingKey->is_active)->toBeTrue();
        expect($signingKey->activated_at)->not->toBeNull();
        expect($signingKey->public_key)->toContain('BEGIN PUBLIC KEY');
        expect(Crypt::decryptString($signingKey->private_key))->toContain('BEGIN PRIVATE KEY');
        expect(SigningKey::query()->count())->toBe(1);
    });

    it('reuses the existing active signing key', function (): void {
        $service = signingKeyService();
        $first = $service->ensureActive();

        $second = $service->ensureActive();

        expect($second->getKey())->toBe($first->getKey());
        expect(SigningKey::query()->count())->toBe(1);
    });

    it('rotates to a new active key keeping the old one published', function (): void {
        $service = signingKeyService();
        $first = $service->ensureActive();

        $next = $service->rotate();

        expect($next->getKey())->not->toBe($first->getKey());
        expect($next->is_active)->toBeTrue();
        expect($first->fresh()->is_active)->toBeFalse();
        expect(SigningKey::query()->count())->toBe(2);
    });

    it('refuses to sign a key without a project', function (): void {
        $apiKey = new ApiKey(['scopes' => ['completions:write']]);
        $apiKey->id = 'key_01ARZ3NDEKTSV4RRFFQ69G5FAV';

        expect(fn () => signingKeyService()->sign($apiKey))->toThrow(RuntimeException::class);
    });

    it('signs a JWT with the active kid and a verifiable EdDSA signature', function (): void {
        $service = signingKeyService();
        $active = $service->ensureActive();
        $apiKey = new ApiKey([
            'scopes' => ['completions:write'],
        ]);
        $apiKey->id = 'key_01ARZ3NDEKTSV4RRFFQ69G5FAV';
        $apiKey->project_id = 'prj_01ARZ3NDEKTSV4RRFFQ69G5FAV';

        $jwt = $service->sign($apiKey);

        $segments = explode('.', $jwt);
        expect($segments)->toHaveCount(3);

        $header = decodeJwtSegment($segments[0]);
        expect($header['alg'])->toBe('EdDSA');
        expect($header['kid'])->toBe($active->id);

        $payload = decodeJwtSegment($segments[1]);
        expect($payload['sub'])->toBe('prj_01ARZ3NDEKTSV4RRFFQ69G5FAV');
        expect($payload['jti'])->toBe('key_01ARZ3NDEKTSV4RRFFQ69G5FAV');
        expect($payload['token_use'])->toBe('project_api_key');
        expect($payload['iss'])->toBe('envai-teams');
        expect($payload['aud'])->toBe('envai-project-api');
        expect($payload['scopes'])->toBe(['completions:write']);
        expect($payload['iat'])->toBeInt();
        expect($payload)->not->toHaveKey('exp');
        expect($payload)->not->toHaveKey('user_id');

        $signature = base64_decode(strtr($segments[2], '-_', '+/'), true);
        expect(strlen((string) $signature))->toBe(64);
        expect(openssl_verify($segments[0].'.'.$segments[1], (string) $signature, $active->public_key, 0))->toBe(1);
    });

    it('embeds the exp claim when an expiration is provided', function (): void {
        $service = signingKeyService();
        $apiKey = new ApiKey([
            'scopes' => ['completions:write'],
        ]);
        $apiKey->id = 'key_01ARZ3NDEKTSV4RRFFQ69G5FAV';
        $apiKey->project_id = 'prj_01ARZ3NDEKTSV4RRFFQ69G5FAV';
        $expiresAt = now()->addDays(30);

        $jwt = $service->sign($apiKey, $expiresAt);

        $payload = decodeJwtSegment(explode('.', $jwt)[1]);
        expect($payload['exp'])->toBe($expiresAt->getTimestamp());
    });

    it('signs with the active key after rotation', function (): void {
        $service = signingKeyService();
        $first = $service->ensureActive();
        $next = $service->rotate();

        $apiKey = new ApiKey([
            'scopes' => ['completions:write'],
        ]);
        $apiKey->id = 'key_01ARZ3NDEKTSV4RRFFQ69G5FAV';
        $apiKey->project_id = 'prj_01ARZ3NDEKTSV4RRFFQ69G5FAV';
        $jwt = $service->sign($apiKey);
        $segments = explode('.', $jwt);
        $header = decodeJwtSegment($segments[0]);

        expect($header['kid'])->toBe($next->id);
        expect($header['kid'])->not->toBe($first->id);
        $signature = base64_decode(strtr($segments[2], '-_', '+/'), true);
        expect(openssl_verify($segments[0].'.'.$segments[1], (string) $signature, $next->public_key, 0))->toBe(1);
    });

    it('exposes the correctness bar for JWKS entries', function (): void {
        $service = signingKeyService();
        $active = $service->ensureActive();

        $jwks = $service->jwks();

        expect($jwks)->toHaveCount(1);
        $entry = $jwks[0];
        expect($entry['kty'])->toBe('OKP');
        expect($entry['crv'])->toBe('Ed25519');
        expect($entry['kid'])->toBe($active->id);
        expect($entry['use'])->toBe('sig');
        expect($entry['alg'])->toBe('EdDSA');
        expect(strlen($entry['x']))->toBe(43);
        expect(strlen((string) base64_decode(strtr($entry['x'], '-_', '+/'), true)))->toBe(32);
    });

    it('lists every published signing key in the JWKS after rotation', function (): void {
        $service = signingKeyService();
        $first = $service->ensureActive();
        $next = $service->rotate();

        $jwks = $service->jwks();

        expect($jwks)->toHaveCount(2);
        expect(array_column($jwks, 'kid'))->toContain($first->id)->toContain($next->id);
    });

    it('writes the execution envelope when the KEK is configured', function (): void {
        config(['services.execution_kek' => base64_encode(str_repeat('k', 32))]);

        $signingKey = signingKeyService()->ensureActive();

        expect($signingKey->execution_private_key_envelope)->not->toBeNull();

        $envelope = new SigningKeyEnvelope(app(JwtCodec::class), (string) config('services.execution_kek'));
        expect($envelope->unwrap($signingKey->id, $signingKey->execution_private_key_envelope))
            ->toBe(Crypt::decryptString($signingKey->private_key));
    });

    it('skips the execution envelope when the KEK is not configured', function (): void {
        config(['services.execution_kek' => null]);

        $signingKey = signingKeyService()->ensureActive();

        expect($signingKey->execution_private_key_envelope)->toBeNull();
    });

    it('throws when a stored public key is not valid PEM', function (): void {
        SigningKey::factory()->create([
            'public_key' => 'not-a-pem',
            'is_active' => false,
        ]);

        expect(fn () => signingKeyService()->jwks())->toThrow(RuntimeException::class);
    });

    it('recovers the existing active key when a concurrent insert wins the race', function (): void {
        $existing = SigningKey::factory()->active()->create();

        $createActive = new ReflectionMethod(signingKeyService(), 'createActive');
        $recovered = $createActive->invoke(signingKeyService());

        expect($recovered->getKey())->toBe($existing->getKey());
        expect(SigningKey::query()->count())->toBe(1);
    });

    it('rethrows the original exception when the race is lost but no active key is left', function (): void {
        $recover = new ReflectionMethod(signingKeyService(), 'recoverActiveAfterRace');
        $exception = queryExceptionWithSqlState('23505');

        expect(fn () => $recover->invoke(signingKeyService(), $exception))->toThrow($exception);
    });

    it('rethrows a unique violation that is not about the active index', function (): void {
        $recover = new ReflectionMethod(signingKeyService(), 'recoverActiveAfterRace');
        $exception = queryExceptionWithSqlState('23502');

        expect(fn () => $recover->invoke(signingKeyService(), $exception))->toThrow($exception);
    });
});
