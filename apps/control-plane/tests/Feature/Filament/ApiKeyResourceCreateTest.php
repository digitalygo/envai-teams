<?php

declare(strict_types=1);

use App\Filament\Resources\ApiKeys\Pages\ManageApiKeys;
use App\Models\ApiKey;
use App\Models\User;
use Illuminate\Log\Logger as LaravelLogger;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\Log;
use Livewire\Livewire;
use Monolog\Handler\TestHandler;
use Monolog\Logger as MonologLogger;

describe('Api key admin create', function (): void {
    beforeEach(function (): void {
        Carbon::setTestNow('2026-09-17 12:00:00');
    });

    afterEach(function (): void {
        Carbon::setTestNow();
    });

    it('creates a key with the fixed scope and a 30 day default expiry', function (): void {
        $user = User::factory()->create();
        $this->actingAs($user);

        Livewire::test(ManageApiKeys::class)
            ->callAction('create', data: ['name' => 'CI token'])
            ->assertHasNoActionErrors();

        $apiKey = ApiKey::query()->where('user_id', $user->getKey())->sole();

        expect($apiKey->name)->toBe('CI token');
        expect($apiKey->scopes)->toBe(['completions:write']);
        expect($apiKey->expires_at->equalTo(now()->addDays(30)))->toBeTrue();
        expect($apiKey->kid)->toBeString();
        expect($apiKey->token_hash)->toHaveLength(64);
    });

    it('applies the requested expiry preset', function (string $expiresIn): void {
        $user = User::factory()->create();
        $this->actingAs($user);

        Livewire::test(ManageApiKeys::class)
            ->callAction('create', data: ['name' => 'Key', 'expires_in' => $expiresIn])
            ->assertHasNoActionErrors();

        $apiKey = ApiKey::query()->where('user_id', $user->getKey())->sole();

        $expected = match ($expiresIn) {
            '30d' => now()->addDays(30),
            '90d' => now()->addDays(90),
            '1y' => now()->addYear(),
            'never' => null,
        };

        if ($expected === null) {
            expect($apiKey->expires_at)->toBeNull();
        } else {
            expect($apiKey->expires_at->equalTo($expected))->toBeTrue();
        }
    })->with(['30d', '90d', '1y', 'never']);

    it('requires a name', function (): void {
        $user = User::factory()->create();
        $this->actingAs($user);

        Livewire::test(ManageApiKeys::class)
            ->callAction('create', data: ['name' => ''])
            ->assertHasActionErrors(['name' => 'required']);

        expect(ApiKey::query()->count())->toBe(0);
    });

    it('reveals the plaintext token once and keeps it out of persisted state', function (): void {
        $user = User::factory()->create();
        $this->actingAs($user);

        $handler = new TestHandler;
        Log::swap(new LaravelLogger(new MonologLogger('testing', [$handler])));

        $component = Livewire::test(ManageApiKeys::class)
            ->callAction('create', data: ['name' => 'CI token']);

        $token = null;
        $component->assertDispatched('api-key-created', function (string $name, array $params) use (&$token): bool {
            $token = $params['token'] ?? null;

            return is_string($token) && str_starts_with($token, 'envai_sk_');
        });

        expect($token)->toBeString()->toStartWith('envai_sk_');

        $apiKey = ApiKey::query()->where('user_id', $user->getKey())->sole();
        $jwt = substr($token, strlen('envai_sk_') + strlen(substr($apiKey->id, 4)));

        expect($apiKey->token_hash)->toBe(hash('sha256', $jwt));

        expect(json_encode(session()->all(), JSON_PARTIAL_OUTPUT_ON_ERROR))->not->toContain($token);
        expect(json_encode(session()->get('filament.notifications'), JSON_PARTIAL_OUTPUT_ON_ERROR))->not->toContain($token);
        expect(json_encode(session()->get('filament.claimed_notifications'), JSON_PARTIAL_OUTPUT_ON_ERROR))->not->toContain($token);

        $store = Cache::store('array')->getStore();
        $storage = (new ReflectionProperty($store, 'storage'))->getValue($store);
        expect(json_encode($storage, JSON_PARTIAL_OUTPUT_ON_ERROR))->not->toContain($token);

        foreach ($handler->getRecords() as $record) {
            expect($record->message)->not->toContain($token);
            expect(json_encode($record->context, JSON_PARTIAL_OUTPUT_ON_ERROR))->not->toContain($token);
        }

        $this->get('/admin/api-keys')->assertOk()->assertDontSee($token, escape: false);

        Livewire::test(ManageApiKeys::class)->assertDontSee($token, escape: false);
    });

    it('ignores tampered owner and scope fields', function (): void {
        $user = User::factory()->create();
        $other = User::factory()->create();
        $this->actingAs($user);

        Livewire::test(ManageApiKeys::class)
            ->callAction('create', data: [
                'name' => 'Tampered',
                'expires_in' => '30d',
                'user_id' => $other->getKey(),
                'scopes' => ['admin'],
            ])
            ->assertHasNoActionErrors();

        $apiKey = ApiKey::query()->sole();

        expect($apiKey->user_id)->toBe($user->getKey());
        expect($apiKey->scopes)->toBe(['completions:write']);
    });
});
