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

const CURATED_CATALOG_TEST_COMMIT = 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa';
const CURATED_CATALOG_TEST_TREE = 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb';

function curatedSyncFakes(mixed $upstream, array $allowed, array $only = [], string $repository = 'digitalygo/envai-teams-models', string $ref = 'main'): void
{
    $catalog = array_map(fn (string $id): array => [
        'model_id' => $id,
        'inference_provider' => 'openrouter',
        'name' => 'Curated '.$id,
        'description' => ['it' => 'Descrizione verificata'],
        'routing' => ['only' => $only[$id] ?? ''],
        'pricing' => ['prompt' => 0.3, 'completion' => 1.2, 'input_cache_read' => 0.006],
    ], $allowed);

    Http::fake([
        'https://openrouter.ai/api/v1/models/user*' => $upstream,
        'https://openrouter.ai/api/v1/models/vendor/a/endpoints' => Http::response(['data' => [
            'id' => 'vendor/a',
            'endpoints' => [
                ['tag' => 'lab', 'context_length' => 100_000, 'max_completion_tokens' => 20_000, 'supported_parameters' => ['tools', 'reasoning']],
                ['tag' => 'other', 'context_length' => 200_000, 'max_completion_tokens' => 80_000, 'supported_parameters' => ['tools', 'reasoning', 'temperature']],
            ],
        ]]),
        'https://api.github.com/repos/'.$repository.'/commits/'.$ref => fn () => Http::response([
            'sha' => CURATED_CATALOG_TEST_COMMIT,
            'commit' => ['tree' => ['sha' => CURATED_CATALOG_TEST_TREE]],
        ]),
        'https://api.github.com/repos/'.$repository.'/git/trees/'.CURATED_CATALOG_TEST_TREE.'*' => fn () => Http::response([
            'sha' => CURATED_CATALOG_TEST_TREE,
            'truncated' => false,
            'tree' => [
                ['path' => 'openrouter/vendor/models.json', 'type' => 'blob', 'mode' => '100644', 'size' => 456],
                ['path' => 'openai/models.json', 'type' => 'blob', 'mode' => '100644', 'size' => 456],
            ],
        ]),
        'https://raw.githubusercontent.com/'.$repository.'/'.CURATED_CATALOG_TEST_COMMIT.'/openrouter/vendor/models.json' => fn () => Http::response($catalog),
    ]);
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
        curatedSyncFakes(Http::response(syncCommandPage(['vendor/a', 'vendor/b', 'vendor/unlisted'])), ['vendor/a', 'vendor/b'], ['vendor/a' => 'lab']);

        $this->artisan('models:sync-openrouter')
            ->expectsOutputToContain('Model catalog synced: 2 created, 0 updated, 0 upstream unavailable.')
            ->assertExitCode(0);

        $row = DB::table('models')->where('id', 'vendor/a')->first();

        expect($row)->not->toBeNull()
            ->and($row->upstream_available)->toBeTrue()
            ->and($row->synced_at)->not->toBeNull()
            ->and($row->display_name)->toBe('Curated vendor/a')
            ->and($row->context_length)->toBe(100_000)
            ->and(json_decode($row->catalog_metadata, true))->toMatchArray([
                'revision' => CURATED_CATALOG_TEST_COMMIT,
                'routing_only' => ['lab'],
                'rates_per_million' => ['prompt' => '0.3', 'completion' => '1.2', 'input_cache_read' => '0.006'],
            ])
            ->and(DB::table('models')->where('id', 'vendor/unlisted')->exists())->toBeFalse();
        Http::assertNotSent(fn ($request) => str_contains($request->url(), '/commits/') && $request->hasHeader('Authorization'));
        Http::assertNotSent(fn ($request) => str_contains($request->url(), '/vendor/b/endpoints'));
    });

    it('retains chat and decisions models while excluding other output modalities', function (): void {
        curatedSyncFakes(Http::response(syncCommandPage(
            ['vendor/text', 'openai/gpt-6-luna-decisions', 'vendor/image-only'],
            architectures: [
                'openai/gpt-6-luna-decisions' => [
                    'input_modalities' => ['text', 'image'],
                    'output_modalities' => ['decisions'],
                ],
                'vendor/image-only' => ['output_modalities' => ['image']],
            ],
        )), ['vendor/text']);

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

    it('can select a different GitHub repository and ref without sending its requests the provider key', function (): void {
        config([
            'envai.model_catalog.repository' => 'https://github.com/acme/custom-models',
            'envai.model_catalog.ref' => 'stable',
        ]);
        curatedSyncFakes(Http::response(syncCommandPage(['vendor/a'])), ['vendor/a'], repository: 'acme/custom-models', ref: 'stable');

        $this->artisan('models:sync-openrouter')->assertExitCode(0);

        Http::assertSent(fn ($request) => $request->url() === 'https://api.github.com/repos/acme/custom-models/commits/stable'
            && ! $request->hasHeader('Authorization'));
        Http::assertSent(fn ($request) => $request->url() === 'https://raw.githubusercontent.com/acme/custom-models/'.CURATED_CATALOG_TEST_COMMIT.'/openrouter/vendor/models.json');
        expect(LlmModel::findOrFail('vendor/a')->catalog_metadata['routing_only'])->toBe([]);
    });

    it('keeps the previous snapshot when the configured catalog cannot be loaded', function (): void {
        LlmModel::factory()->create(['id' => 'vendor/existing', 'upstream_available' => true]);
        Http::fake([
            'https://openrouter.ai/api/v1/models/user*' => Http::response(syncCommandPage(['vendor/a'])),
            'https://api.github.com/*' => Http::response([], 503),
        ]);

        $this->artisan('models:sync-openrouter')
            ->expectsOutputToContain('GitHub model catalog could not be fetched')
            ->assertExitCode(1);

        expect(LlmModel::findOrFail('vendor/existing')->upstream_available)->toBeTrue()
            ->and(LlmModel::find('vendor/a'))->toBeNull();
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
        curatedSyncFakes(Http::response([
            'data' => [['id' => 'vendor/a']],
            'total_count' => 1,
            'links' => ['next' => null],
        ]), ['vendor/a']);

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
        LlmModel::factory()->create(['id' => 'vendor/a', 'upstream_available' => true]);
        foreach (range(1, 20) as $index) {
            LlmModel::factory()->create(['id' => 'vendor/removed-'.$index, 'upstream_available' => true]);
        }

        curatedSyncFakes(
            Http::sequence()->push(syncCommandPage(['vendor/a']))->push(syncCommandPage(['vendor/a', 'vendor/b'])),
            ['vendor/a', 'vendor/b'],
        );

        $this->artisan('models:sync-openrouter')
            ->expectsOutputToContain('shrink was not confirmed')
            ->assertExitCode(1);

        expect(DB::table('models')->where('upstream_available', true)->count())->toBe(21)
            ->and(DB::table('models')->where('id', 'vendor/a')->value('synced_at'))->toBeNull();
    });

    it('does not request confirmation when the snapshot loses exactly 95 percent', function (): void {
        LlmModel::factory()->create(['id' => 'vendor/a', 'upstream_available' => true]);
        foreach (range(1, 19) as $index) {
            LlmModel::factory()->create(['id' => 'vendor/removed-'.$index, 'upstream_available' => true]);
        }

        curatedSyncFakes(Http::sequence()->push(syncCommandPage(['vendor/a'])), ['vendor/a']);

        $this->artisan('models:sync-openrouter')->assertExitCode(0);

        expect(DB::table('models')->where('upstream_available', true)->pluck('id')->all())->toBe(['vendor/a']);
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

        curatedSyncFakes(fn () => Http::response(syncCommandPage(['vendor/new'])), ['vendor/new']);

        $this->artisan('models:sync-openrouter')
            ->expectsOutputToContain('older than the last applied sync')
            ->assertExitCode(1);

        expect(DB::table('models')->where('id', 'vendor/new')->exists())->toBeFalse();
    });

    it('fails safely without leaking details on unexpected sync errors', function (): void {
        Http::fake(function ($request) {
            if (str_starts_with($request->url(), 'https://openrouter.ai/')) {
                return Http::response(syncCommandPage(['vendor/a']));
            }

            throw new RuntimeException('SQLSTATE simulated internal failure');
        });

        $this->artisan('models:sync-openrouter')
            ->expectsOutputToContain('Model catalog sync failed.')
            ->doesntExpectOutputToContain('SQLSTATE')
            ->assertExitCode(1);

        expect(DB::table('models')->count())->toBe(0);
    });
});
