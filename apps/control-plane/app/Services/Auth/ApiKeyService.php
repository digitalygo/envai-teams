<?php

declare(strict_types=1);

namespace App\Services\Auth;

use App\Models\ApiKey;
use App\Models\User;
use Illuminate\Redis\Connections\Connection;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\Redis;
use Illuminate\Support\Str;

final class ApiKeyService
{
    public function __construct(
        private readonly SigningKeyService $signingKeys,
    ) {}

    /**
     * @param  list<string>|null  $scopes
     * @return array{0: ApiKey, 1: string}
     */
    public function create(User $user, string $name, ?array $scopes = null, ?string $expiresIn = null): array
    {
        $apiKey = new ApiKey([
            'name' => $name,
            'scopes' => $scopes ?? ['completions:write'],
            'kid' => $this->signingKeys->ensureActive()->id,
            'expires_at' => $this->resolveExpiration($expiresIn),
        ]);
        $apiKey->id = ApiKey::prefix().'_'.(string) Str::ulid();
        $apiKey->owner()->associate($user);

        $jwt = $this->signingKeys->sign($apiKey, $apiKey->expires_at);
        $apiKey->forceFill(['token_hash' => hash('sha256', $jwt)])->save();

        $token = config('envai.api_keys.token_prefix').substr($apiKey->id, 4).$jwt;

        return [$apiKey, $token];
    }

    public function revoke(ApiKey $apiKey): ApiKey
    {
        if ($apiKey->revoked_at === null) {
            $apiKey->forceFill(['revoked_at' => now()])->save();
        }

        $this->denyList()->sadd(config('envai.api_keys.deny_list.key'), $apiKey->id);

        return $apiKey;
    }

    /**
     * @return list<array{kty: string, crv: string, x: string, kid: string, use: string, alg: string}>
     */
    public function jwks(): array
    {
        return $this->signingKeys->jwks();
    }

    private function resolveExpiration(?string $expiresIn): ?Carbon
    {
        return match ($expiresIn) {
            '30d' => now()->addDays(30),
            '90d' => now()->addDays(90),
            '1y' => now()->addYear(),
            default => null,
        };
    }

    private function denyList(): Connection
    {
        return Redis::connection(config('envai.api_keys.deny_list.connection'));
    }
}
