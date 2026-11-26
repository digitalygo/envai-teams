<?php

declare(strict_types=1);

use App\Auth\ApiKeyGuard;
use App\Auth\ProjectKeyPrincipal;
use App\Models\ApiKey;
use App\Models\Project;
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

function guardProject(): Project
{
    return Project::factory()->create();
}

function mintedTokenFor(Project $project, ?User $creator = null): string
{
    [, $token] = app(ApiKeyService::class)->createForProject($project, $creator, 'guard token', null, 'never');

    return $token;
}

function decryptSigningKeyPrivate(SigningKey $signingKey): string
{
    return Crypt::decryptString($signingKey->private_key);
}

function signedToken(array $claims, ?SigningKey $signingKey = null): string
{
    $active = $signingKey ?? app(SigningKeyService::class)->ensureActive();
    $codec = app(JwtCodec::class);
    $header = $codec->base64UrlEncode((string) json_encode(['alg' => 'EdDSA', 'kid' => $active->id]));
    $payload = $codec->base64UrlEncode((string) json_encode($claims));
    $signature = $codec->sign($header.'.'.$payload, decryptSigningKeyPrivate($active));

    return $header.'.'.$payload.'.'.$codec->base64UrlEncode($signature);
}

function projectClaims(Project $project, ApiKey $apiKey, array $overrides = []): array
{
    return [
        'sub' => $project->getKey(),
        'jti' => $apiKey->getKey(),
        'token_use' => 'project_api_key',
        'iss' => 'envai-teams',
        'aud' => 'envai-project-api',
        'scopes' => ['completions:write'],
        'iat' => now()->getTimestamp(),
        ...$overrides,
    ];
}

describe('ApiKeyGuard', function (): void {
    it('resolves the project principal for a valid token', function (): void {
        $project = guardProject();
        $token = mintedTokenFor($project);

        $resolved = apiKeyGuard()->verify($token);

        expect($resolved)->toBeInstanceOf(ProjectKeyPrincipal::class);
        expect($resolved?->projectId())->toBe($project->getKey());
    });

    it('accepts tokens signed with a retired key and with the new key after rotation', function (): void {
        $project = guardProject();
        $service = app(SigningKeyService::class);
        $retired = $service->ensureActive();
        $tokenA = mintedTokenFor($project);

        $service->rotate();
        $active = $service->ensureActive();
        $tokenB = mintedTokenFor($project);

        $kidOf = function (string $token): string {
            $header = json_decode((string) base64_decode(strtr(explode('.', substr($token, 35))[0], '-_', '+/'), true), true);

            return $header['kid'];
        };

        expect($retired->fresh()->is_active)->toBeFalse();
        expect($kidOf($tokenA))->toBe($retired->id);
        expect($kidOf($tokenB))->toBe($active->id);

        expect(apiKeyGuard()->verify($tokenA)?->projectId())->toBe($project->getKey());
        expect(apiKeyGuard()->verify($tokenB)?->projectId())->toBe($project->getKey());
    });

    it('resolves the principal from the bearer header', function (): void {
        $project = guardProject();
        $token = mintedTokenFor($project);
        $request = Request::create('/api/v1/workspaces', 'GET', [], [], [], ['HTTP_AUTHORIZATION' => "Bearer {$token}"]);

        expect(apiKeyGuard()($request)?->projectId())->toBe($project->getKey());
    });

    it('returns null when no bearer token is present', function (): void {
        $request = Request::create('/api/v1/workspaces', 'GET');

        expect(apiKeyGuard()($request))->toBeNull();
    });

    it('returns null for an empty or malformed authorization header', function (): void {
        $empty = Request::create('/api/v1/workspaces', 'GET', [], [], [], ['HTTP_AUTHORIZATION' => 'Bearer ']);
        $basic = Request::create('/api/v1/workspaces', 'GET', [], [], [], ['HTTP_AUTHORIZATION' => 'Basic abc']);

        expect(apiKeyGuard()($empty))->toBeNull();
        expect(apiKeyGuard()($basic))->toBeNull();
    });

    it('returns null for a token without the envai prefix', function (): void {
        $token = substr(mintedTokenFor(guardProject()), 9);

        expect(apiKeyGuard()->verify($token))->toBeNull();
    });

    it('returns null for a token that is too short', function (): void {
        expect(apiKeyGuard()->verify('envai_sk_short'))->toBeNull();
    });

    it('returns null for a jwt without three segments', function (): void {
        $token = 'envai_sk_'.str_repeat('A', 26).'header.payload';

        expect(apiKeyGuard()->verify($token))->toBeNull();
    });

    it('returns null for an invalid outer ulid', function (): void {
        $token = 'envai_sk_'.str_repeat('a', 26).'header.payload.signature';

        expect(apiKeyGuard()->verify($token))->toBeNull();
    });

    it('returns null when the header segment is not valid base64url', function (): void {
        $token = 'envai_sk_'.str_repeat('A', 26).'!!!.e30.c2ln';

        expect(apiKeyGuard()->verify($token))->toBeNull();
    });

    it('returns null when the header is not valid json', function (): void {
        $codec = app(JwtCodec::class);
        $jwt = $codec->base64UrlEncode('not-json').'.'.$codec->base64UrlEncode('{}').'.c2ln';

        expect(apiKeyGuard()->verify('envai_sk_'.str_repeat('A', 26).$jwt))->toBeNull();
    });

    it('returns null when the header misses the kid', function (): void {
        $codec = app(JwtCodec::class);
        $jwt = $codec->base64UrlEncode((string) json_encode(['alg' => 'EdDSA'])).'.'.$codec->base64UrlEncode('{}').'.c2ln';

        expect(apiKeyGuard()->verify('envai_sk_'.str_repeat('A', 26).$jwt))->toBeNull();
    });

    it('returns null when the header algorithm is not EdDSA', function (): void {
        $codec = app(JwtCodec::class);
        $jwt = $codec->base64UrlEncode((string) json_encode(['alg' => 'HS256', 'kid' => 'sig_01ARZ3NDEKTSV4RRFFQ69G5FAV'])).'.'.$codec->base64UrlEncode('{}').'.c2ln';

        expect(apiKeyGuard()->verify('envai_sk_'.str_repeat('A', 26).$jwt))->toBeNull();
    });

    it('returns null for an unknown kid', function (): void {
        $codec = app(JwtCodec::class);
        $header = $codec->base64UrlEncode((string) json_encode(['alg' => 'EdDSA', 'kid' => 'sig_unknown']));
        $payload = $codec->base64UrlEncode((string) json_encode(['sub' => 'prj_x', 'jti' => 'key_x']));
        $jwt = $header.'.'.$payload.'.c2ln';

        expect(apiKeyGuard()->verify('envai_sk_'.str_repeat('A', 26).$jwt))->toBeNull();
    });

    it('returns null when the signature segment is not valid base64url', function (): void {
        $active = app(SigningKeyService::class)->ensureActive();
        $codec = app(JwtCodec::class);
        $header = $codec->base64UrlEncode((string) json_encode(['alg' => 'EdDSA', 'kid' => $active->id]));
        $payload = $codec->base64UrlEncode((string) json_encode(['sub' => 'prj_x', 'jti' => 'key_x']));
        $jwt = $header.'.'.$payload.'.!!!';

        expect(apiKeyGuard()->verify('envai_sk_'.str_repeat('A', 26).$jwt))->toBeNull();
    });

    it('returns null for a tampered signature', function (): void {
        $token = mintedTokenFor(guardProject());
        $jwt = substr($token, 35);
        $segments = explode('.', $jwt);
        $signature = base64_decode(strtr($segments[2], '-_', '+/'), true);
        $signature[0] = $signature[0] === "\x00" ? "\x01" : "\x00";
        $tamperedSignature = rtrim(strtr(base64_encode($signature), '+/', '-_'), '=');
        $tampered = 'envai_sk_'.substr($token, 9, 26).$segments[0].'.'.$segments[1].'.'.$tamperedSignature;

        expect(apiKeyGuard()->verify($tampered))->toBeNull();
    });

    it('returns null when the payload segment is not valid base64url', function (): void {
        $active = app(SigningKeyService::class)->ensureActive();
        $codec = app(JwtCodec::class);
        $header = $codec->base64UrlEncode((string) json_encode(['alg' => 'EdDSA', 'kid' => $active->id]));
        $payloadSegment = '!!!';
        $signature = $codec->sign($header.'.'.$payloadSegment, decryptSigningKeyPrivate($active));
        $jwt = $header.'.'.$payloadSegment.'.'.$codec->base64UrlEncode($signature);

        expect(apiKeyGuard()->verify('envai_sk_'.str_repeat('A', 26).$jwt))->toBeNull();
    });

    it('returns null when the payload is not valid json', function (): void {
        $active = app(SigningKeyService::class)->ensureActive();
        $codec = app(JwtCodec::class);
        $header = $codec->base64UrlEncode((string) json_encode(['alg' => 'EdDSA', 'kid' => $active->id]));
        $payloadSegment = $codec->base64UrlEncode('not-json');
        $signature = $codec->sign($header.'.'.$payloadSegment, decryptSigningKeyPrivate($active));
        $jwt = $header.'.'.$payloadSegment.'.'.$codec->base64UrlEncode($signature);

        expect(apiKeyGuard()->verify('envai_sk_'.str_repeat('A', 26).$jwt))->toBeNull();
    });

    it('returns null when the token is expired via the exp claim', function (): void {
        $project = guardProject();
        $apiKey = ApiKey::factory()->create(['project_id' => $project->getKey()]);
        $jwt = app(SigningKeyService::class)->sign($apiKey, now()->subMinute());
        $token = 'envai_sk_'.substr($apiKey->id, 4).$jwt;

        expect(apiKeyGuard()->verify($token))->toBeNull();
    });

    it('rejects a legacy user subject and the wrong typed claims', function (string $claim, mixed $value): void {
        $project = guardProject();
        $apiKey = ApiKey::factory()->create(['project_id' => $project->getKey()]);
        $claims = projectClaims($project, $apiKey, [$claim => $value]);
        $jwt = signedToken($claims);
        $token = 'envai_sk_'.substr($apiKey->id, 4).$jwt;

        expect(apiKeyGuard()->verify($token))->toBeNull();
    })->with([
        ['sub', 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV'],
        ['token_use', 'user'],
        ['iss', 'other'],
        ['aud', 'other'],
    ]);

    it('rejects a token without a positive issued at', function (): void {
        $project = guardProject();
        $apiKey = ApiKey::factory()->create(['project_id' => $project->getKey()]);
        $jwt = signedToken(projectClaims($project, $apiKey, ['iat' => 0]));
        $token = 'envai_sk_'.substr($apiKey->id, 4).$jwt;

        expect(apiKeyGuard()->verify($token))->toBeNull();
    });

    it('rejects an extra human claim in the payload', function (): void {
        $project = guardProject();
        $apiKey = ApiKey::factory()->create(['project_id' => $project->getKey()]);
        $jwt = signedToken(projectClaims($project, $apiKey, ['user_id' => 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV']));
        $token = 'envai_sk_'.substr($apiKey->id, 4).$jwt;

        expect(apiKeyGuard()->verify($token))->toBeNull();
    });

    it('rejects a token without the required scope', function (): void {
        $project = guardProject();
        $apiKey = ApiKey::factory()->create(['project_id' => $project->getKey()]);
        $jwt = signedToken(projectClaims($project, $apiKey, ['scopes' => []]));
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

        expect(apiKeyGuard()->verify('envai_sk_'.str_repeat('A', 26).$jwt))->toBeNull();
    });

    it('returns null when no api key row matches the jti', function (): void {
        $project = guardProject();
        $keyId = 'key_01ARZ3NDEKTSV4RRFFQ69G5FAV';
        $jwt = signedToken([
            'sub' => $project->getKey(),
            'jti' => $keyId,
            'token_use' => 'project_api_key',
            'iss' => 'envai-teams',
            'aud' => 'envai-project-api',
            'scopes' => ['completions:write'],
            'iat' => now()->getTimestamp(),
        ]);

        expect(apiKeyGuard()->verify('envai_sk_'.substr($keyId, 4).$jwt))->toBeNull();
    });

    it('returns null when the api key project does not match the subject', function (): void {
        $project = guardProject();
        $other = guardProject();
        $apiKey = ApiKey::factory()->create(['project_id' => $other->getKey()]);
        $jwt = signedToken(projectClaims($project, $apiKey));
        $token = 'envai_sk_'.substr($apiKey->id, 4).$jwt;

        expect(apiKeyGuard()->verify($token))->toBeNull();
    });

    it('returns null when the stored token hash does not match the token', function (): void {
        $project = guardProject();
        $token = mintedTokenFor($project);
        $jti = substr($token, 9, 26);
        ApiKey::query()->where('id', 'key_'.$jti)->update(['token_hash' => hash('sha256', 'other')]);

        expect(apiKeyGuard()->verify($token))->toBeNull();
    });

    it('returns null when the api key has been revoked', function (): void {
        $project = guardProject();
        $token = mintedTokenFor($project);
        $jti = substr($token, 9, 26);
        $apiKey = ApiKey::query()->where('id', 'key_'.$jti)->firstOrFail();
        app(ApiKeyService::class)->revoke($apiKey);

        expect(apiKeyGuard()->verify($token))->toBeNull();
    });

    it('returns null when the api key row has expired', function (): void {
        $project = guardProject();
        $apiKey = ApiKey::factory()->create([
            'project_id' => $project->getKey(),
            'expires_at' => now()->subDay(),
        ]);
        $jwt = app(SigningKeyService::class)->sign($apiKey);
        $token = 'envai_sk_'.substr($apiKey->id, 4).$jwt;

        expect(apiKeyGuard()->verify($token))->toBeNull();
    });

    it('rejects a one-hour key after the server row expires', function (): void {
        $project = guardProject();
        [, $token] = app(ApiKeyService::class)->createForProject($project, null, 'chat credential', null, '1h');
        $apiKey = ApiKey::query()->where('name', 'chat credential')->firstOrFail();

        expect(apiKeyGuard()->verify($token)?->projectId())->toBe($project->getKey());

        $this->travel(3601)->seconds();

        expect($apiKey->fresh()->expires_at?->isPast())->toBeTrue();
        expect(apiKeyGuard()->verify($token))->toBeNull();
    });

    it('keeps the key valid after the creator is deleted', function (): void {
        $creator = User::factory()->create();
        $project = guardProject();
        $token = mintedTokenFor($project, $creator);
        $creator->delete();

        expect(apiKeyGuard()->verify($token)?->projectId())->toBe($project->getKey());
    });

    it('returns null when the project is deleted', function (): void {
        $project = guardProject();
        $token = mintedTokenFor($project);
        $project->delete();

        expect(apiKeyGuard()->verify($token))->toBeNull();
    });

    it('returns null when the company is deleted', function (): void {
        $project = guardProject();
        $token = mintedTokenFor($project);
        $project->company->delete();

        expect(apiKeyGuard()->verify($token))->toBeNull();
    });

    it('returns null when the user no longer exists in a legacy-shaped token', function (): void {
        $user = User::factory()->create();
        $project = guardProject();
        $apiKey = ApiKey::factory()->create(['project_id' => $project->getKey()]);
        $jwt = signedToken(projectClaims($project, $apiKey, ['sub' => $user->getKey()]));
        $user->delete();
        $token = 'envai_sk_'.substr($apiKey->id, 4).$jwt;

        expect(apiKeyGuard()->verify($token))->toBeNull();
    });
});
