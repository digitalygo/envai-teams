<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\User;
use Illuminate\Log\Logger;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\Log;
use Monolog\Handler\TestHandler;
use Monolog\Logger as MonologLogger;

describe('Retired api key admin create', function (): void {
    beforeEach(function (): void {
        Carbon::setTestNow('2026-09-17 12:00:00');
    });

    afterEach(function (): void {
        Carbon::setTestNow();
    });

    it('retires the create surface and creates no key with a default expiry', function (): void {
        $superAdmin = User::factory()->superAdmin()->create();

        $this->actingAs($superAdmin)->get('/admin/api-keys')->assertNotFound();

        expect(ApiKey::query()->count())->toBe(0)
            ->and(class_exists('App\\Filament\\Resources\\ApiKeys\\Pages\\ManageApiKeys'))->toBeFalse();
    });

    it('retires every expiry preset without creating keys', function (string $expiresIn): void {
        $superAdmin = User::factory()->superAdmin()->create();

        $this->actingAs($superAdmin)
            ->postJson('/admin/api-keys', ['name' => 'Key', 'expires_in' => $expiresIn])
            ->assertNotFound();

        expect(ApiKey::query()->count())->toBe(0);
    })->with(['30d', '90d', '1y', 'never']);

    it('retires the create form so a name cannot produce a key', function (): void {
        $superAdmin = User::factory()->superAdmin()->create();

        $this->actingAs($superAdmin)
            ->postJson('/admin/api-keys', ['name' => ''])
            ->assertNotFound();

        expect(ApiKey::query()->count())->toBe(0);
    });

    it('does not reveal or persist a plaintext token through the retired surface', function (): void {
        $superAdmin = User::factory()->superAdmin()->create();
        $handler = new TestHandler;
        Log::swap(new Logger(new MonologLogger('testing', [$handler])));

        $response = $this->actingAs($superAdmin)->get('/admin/api-keys');

        $response->assertNotFound();
        expect($response->getContent())->not->toContain('envai_sk_')
            ->and(ApiKey::query()->count())->toBe(0)
            ->and(json_encode($handler->getRecords(), JSON_PARTIAL_OUTPUT_ON_ERROR))->not->toContain('envai_sk_');
    });

    it('ignores tampered owner and scope fields with no credential mutation', function (): void {
        $superAdmin = User::factory()->superAdmin()->create();
        $other = User::factory()->create();

        $this->actingAs($superAdmin)
            ->postJson('/admin/api-keys', [
                'name' => 'Tampered',
                'expires_in' => '30d',
                'user_id' => $other->getKey(),
                'scopes' => ['admin'],
            ])
            ->assertNotFound();

        expect(ApiKey::query()->count())->toBe(0)
            ->and(class_exists('App\\Filament\\Resources\\ApiKeys\\ApiKeyResource'))->toBeFalse();
    });

    it('does not expose a livewire action for creating keys', function (): void {
        $superAdmin = User::factory()->superAdmin()->create();

        expect(class_exists('App\\Filament\\Resources\\ApiKeys\\Pages\\ManageApiKeys'))->toBeFalse()
            ->and(class_exists('App\\Filament\\Resources\\ApiKeys\\ApiKeyResource'))->toBeFalse();

        $this->actingAs($superAdmin)->get('/admin/api-keys')->assertNotFound();

        expect(ApiKey::query()->count())->toBe(0);
    });
});
