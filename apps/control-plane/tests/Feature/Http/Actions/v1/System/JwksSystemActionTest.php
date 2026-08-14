<?php

declare(strict_types=1);

use App\Models\SigningKey;
use App\Services\Auth\SigningKeyService;

describe('Jwks endpoint', function (): void {
    it('serves the active signing key as a public OKP Ed25519 entry', function (): void {
        $active = app(SigningKeyService::class)->ensureActive();

        $response = $this->getJson('/.well-known/jwks.json');

        $response
            ->assertOk()
            ->assertJsonCount(1, 'keys')
            ->assertJsonPath('keys.0.kty', 'OKP')
            ->assertJsonPath('keys.0.crv', 'Ed25519')
            ->assertJsonPath('keys.0.kid', $active->id)
            ->assertJsonPath('keys.0.use', 'sig')
            ->assertJsonPath('keys.0.alg', 'EdDSA');

        $x = $response->json('keys.0.x');
        expect(strlen((string) $x))->toBe(43);
        expect(strlen((string) base64_decode(strtr((string) $x, '-_', '+/'), true)))->toBe(32);
    });

    it('keeps serving both keys after rotation', function (): void {
        $service = app(SigningKeyService::class);
        $first = $service->ensureActive();
        $next = $service->rotate();

        $response = $this->getJson('/.well-known/jwks.json');

        $response
            ->assertOk()
            ->assertJsonCount(2, 'keys');
        $kids = collect($response->json('keys'))->pluck('kid')->all();
        expect($kids)->toContain($first->id)->toContain($next->id);
        expect(collect($response->json('keys'))->pluck('x')->every(fn (string $x): bool => strlen($x) === 43))->toBeTrue();
    });

    it('is public and requires no authentication', function (): void {
        $this->getJson('/.well-known/jwks.json')
            ->assertOk()
            ->assertJsonStructure(['keys']);
    });

    it('returns an empty keys document when no signing key exists', function (): void {
        expect(SigningKey::query()->count())->toBe(0);

        $this->getJson('/.well-known/jwks.json')
            ->assertOk()
            ->assertExactJson(['keys' => []]);
    });
});
