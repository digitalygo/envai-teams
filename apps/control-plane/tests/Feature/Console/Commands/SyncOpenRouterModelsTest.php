<?php

declare(strict_types=1);

use App\Models\LlmModel;
use App\Models\ModelDefault;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;

function syncCommandPage(array $ids, ?string $next = null, ?int $totalCount = null, array $architectures = []): array
{
    return [
        'data' => array_map(fn (string $id): array => [
            'id' => $id,
            'name' => 'Model '.$id,
            'created' => 1_700_000_000,
            'description' => 'Synced model.',
            'architecture' => $architectures[$id] ?? ['output_modalities' => ['text']],
            'pricing' => ['prompt' => '0.000001'],
        ], $ids),
        'total_count' => $totalCount ?? count($ids),
        'links' => ['next' => $next],
    ];
}

beforeEach(function (): void {
    ModelDefault::query()->delete();
    LlmModel::query()->delete();

    config([
        'services.openrouter.api_key' => 'test-key',
        'services.openrouter.base_url' => 'https://openrouter.ai/api/v1',
        'envai.model_catalog.retry_delay_milliseconds' => 0,
    ]);
});

describe('SyncOpenRouterModels command', function (): void {
    it('synchronizes the catalog and reports aggregate counts', function (): void {
        Http::fake(['*' => Http::response(syncCommandPage(['vendor/a', 'vendor/b']))]);

        $this->artisan('models:sync-openrouter')
            ->expectsOutputToContain('Model catalog synced: 2 created, 0 updated, 0 upstream unavailable.')
            ->assertExitCode(0);

        $row = DB::table('models')->where('id', 'vendor/a')->first();

        expect($row)->not->toBeNull()
            ->and($row->upstream_available)->toBeTrue()
            ->and($row->synced_at)->not->toBeNull();
    });

    it('retains chat and decisions models while excluding other output modalities', function (): void {
        Http::fake(['*' => Http::response(syncCommandPage(
            ['vendor/text', 'openai/gpt-6-luna-decisions', 'vendor/image-only'],
            architectures: [
                'openai/gpt-6-luna-decisions' => [
                    'input_modalities' => ['text', 'image'],
                    'output_modalities' => ['decisions'],
                ],
                'vendor/image-only' => ['output_modalities' => ['image']],
            ],
        ))]);

        $this->artisan('models:sync-openrouter')
            ->expectsOutputToContain('Model catalog synced: 2 created, 0 updated, 0 upstream unavailable.')
            ->assertExitCode(0);

        $decisions = DB::table('models')->where('id', 'openai/gpt-6-luna-decisions')->first();

        expect($decisions)->not->toBeNull()
            ->and($decisions->upstream_available)->toBeTrue()
            ->and(json_decode($decisions->architecture, true))->toBe([
                'input_modalities' => ['text', 'image'],
                'output_modalities' => ['decisions'],
            ])
            ->and(DB::table('models')->where('id', 'vendor/image-only')->exists())->toBeFalse();
    });

    it('fails with a nonzero exit code when the api key is missing', function (): void {
        config(['services.openrouter.api_key' => null]);
        Http::fake();

        $this->artisan('models:sync-openrouter')
            ->expectsOutputToContain('not configured')
            ->assertExitCode(1);

        Http::assertNothingSent();
        expect(DB::table('models')->count())->toBe(0);
    });

    it('fails without leaking the response body on upstream errors', function (): void {
        Http::fake(['*' => Http::response(['error' => ['message' => 'Unauthorized super secret body']], 401)]);

        $this->artisan('models:sync-openrouter')
            ->doesntExpectOutputToContain('super secret body')
            ->assertExitCode(1);

        Http::assertSentCount(1);
        expect(DB::table('models')->count())->toBe(0);
    });

    it('writes nothing when the snapshot is malformed', function (): void {
        Http::fake(['*' => Http::response([
            'data' => [['id' => 'vendor/a']],
            'total_count' => 1,
            'links' => ['next' => null],
        ])]);

        $this->artisan('models:sync-openrouter')
            ->expectsOutputToContain('snapshot is invalid')
            ->assertExitCode(1);

        expect(DB::table('models')->count())->toBe(0);
    });

    it('writes nothing and keeps availability when pagination fails halfway', function (): void {
        $existing = LlmModel::factory()->create(['id' => 'vendor/existing', 'upstream_available' => true]);

        Http::fakeSequence()
            ->push(syncCommandPage(['vendor/a'], '/api/v1/models?offset=1&limit=1', 2))
            ->push('', 500)
            ->push('', 500)
            ->push('', 500);

        $this->artisan('models:sync-openrouter')
            ->expectsOutputToContain('status 500')
            ->assertExitCode(1);

        expect(DB::table('models')->count())->toBe(1)
            ->and($existing->fresh()->upstream_available)->toBeTrue()
            ->and(DB::table('models')->where('id', 'vendor/a')->exists())->toBeFalse();
    });

    it('writes nothing when a shrink is not confirmed', function (): void {
        foreach (['vendor/a', 'vendor/b', 'vendor/c', 'vendor/d'] as $id) {
            LlmModel::factory()->create(['id' => $id, 'upstream_available' => true]);
        }

        Http::fakeSequence()
            ->push(syncCommandPage(['vendor/a']))
            ->push(syncCommandPage(['vendor/a', 'vendor/b']));

        $this->artisan('models:sync-openrouter')
            ->expectsOutputToContain('shrink was not confirmed')
            ->assertExitCode(1);

        expect(DB::table('models')->where('upstream_available', true)->count())->toBe(4)
            ->and(DB::table('models')->where('id', 'vendor/a')->value('synced_at'))->toBeNull();
    });

    it('skips a run while another sync holds the lock', function (): void {
        $lock = Cache::lock('envai:model-catalog:openrouter-sync', 60);
        expect($lock->get())->toBeTrue();

        Http::fake();

        try {
            $this->artisan('models:sync-openrouter')
                ->expectsOutputToContain('already running')
                ->assertExitCode(0);
        } finally {
            $lock->release();
        }

        Http::assertNothingSent();
        expect(DB::table('models')->count())->toBe(0);
    });

    it('fails without writing when the snapshot is older than the applied sync', function (): void {
        LlmModel::factory()->create([
            'id' => 'vendor/existing',
            'upstream_available' => true,
            'last_seen_at' => CarbonImmutable::now(),
            'synced_at' => CarbonImmutable::now()->addHour(),
        ]);

        Http::fake(['*' => Http::response(syncCommandPage(['vendor/new']))]);

        $this->artisan('models:sync-openrouter')
            ->expectsOutputToContain('older than the last applied sync')
            ->assertExitCode(1);

        expect(DB::table('models')->where('id', 'vendor/new')->exists())->toBeFalse();
    });

    it('fails safely without leaking details on unexpected sync errors', function (): void {
        Http::fake(['*' => Http::response(syncCommandPage([str_repeat('x', 300)]))]);

        $this->artisan('models:sync-openrouter')
            ->expectsOutputToContain('Model catalog sync failed.')
            ->doesntExpectOutputToContain('SQLSTATE')
            ->assertExitCode(1);

        expect(DB::table('models')->count())->toBe(0);
    });
});
