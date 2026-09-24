<?php

declare(strict_types=1);

use App\Models\LlmModel;
use App\Models\ModelDefault;
use App\Services\ModelCatalog\Data\ModelCatalogSnapshot;
use App\Services\ModelCatalog\Data\ModelCatalogSyncResult;
use App\Services\ModelCatalog\Data\OpenRouterModelCatalogFetch;
use App\Services\ModelCatalog\Exceptions\ModelCatalogSyncException;
use App\Services\ModelCatalog\ModelCatalogReconciler;
use App\Services\ModelCatalog\ModelCatalogSnapshotFactory;
use Carbon\CarbonImmutable;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\DB;

function testReconciler(int $shrinkThresholdPercent = 20): ModelCatalogReconciler
{
    return new ModelCatalogReconciler(
        shrinkThresholdPercent: $shrinkThresholdPercent,
        lockKey: 'envai:model-catalog:test-lock',
        lockSeconds: 60,
    );
}

function testCatalogEntry(array $overrides = []): array
{
    return array_merge([
        'id' => 'vendor/a',
        'name' => 'Model A',
        'created' => 1_700_000_000,
        'description' => 'A catalog model.',
        'context_length' => 128_000,
        'pricing' => ['prompt' => '0.000001'],
        'architecture' => ['output_modalities' => ['text']],
        'top_provider' => ['max_completion_tokens' => 4096, 'is_moderated' => false],
    ], $overrides);
}

function testCatalogSnapshot(array $entries, ?CarbonImmutable $capturedAt = null): ModelCatalogSnapshot
{
    return (new ModelCatalogSnapshotFactory)->create(new OpenRouterModelCatalogFetch(
        $entries,
        $capturedAt ?? CarbonImmutable::now(),
    ));
}

function reconcileTestCatalog(ModelCatalogSnapshot $snapshot, ?ModelCatalogSnapshot $confirmation = null): ModelCatalogSyncResult
{
    return testReconciler()->reconcile(
        fn (): ModelCatalogSnapshot => $snapshot,
        fn (): ModelCatalogSnapshot => $confirmation ?? $snapshot,
    );
}

beforeEach(function (): void {
    ModelDefault::query()->delete();
    LlmModel::query()->delete();
});

describe('model catalog reconciler', function (): void {
    it('upserts every snapshot entry and marks it seen', function (): void {
        $result = reconcileTestCatalog(testCatalogSnapshot([
            testCatalogEntry(['id' => 'vendor/a']),
            testCatalogEntry(['id' => 'vendor/b']),
        ]));

        expect($result->created)->toBe(2)
            ->and($result->updated)->toBe(0)
            ->and($result->unavailable)->toBe(0)
            ->and($result->overlapping)->toBeFalse();

        $row = DB::table('models')->where('id', 'vendor/a')->first();

        expect($row)->not->toBeNull()
            ->and($row->provider)->toBe('vendor')
            ->and($row->display_name)->toBe('Model A')
            ->and($row->description)->toBe('A catalog model.')
            ->and($row->upstream_available)->toBeTrue()
            ->and($row->last_seen_at)->not->toBeNull()
            ->and($row->synced_at)->not->toBeNull()
            ->and($row->created_at)->not->toBeNull()
            ->and($row->upstream_payload_hash)->toHaveLength(64)
            ->and(json_decode($row->pricing, true))->toBe(['prompt' => '0.000001']);
    });

    it('persists an empty supported parameters collection as an empty json array', function (): void {
        reconcileTestCatalog(testCatalogSnapshot([
            testCatalogEntry(['supported_parameters' => []]),
        ]));

        $row = DB::table('models')->where('id', 'vendor/a')->first();

        expect($row->supported_parameters)->toBe('[]');
    });

    it('is idempotent and preserves the original created_at', function (): void {
        reconcileTestCatalog(testCatalogSnapshot([testCatalogEntry()]));

        $createdAt = DB::table('models')->where('id', 'vendor/a')->value('created_at');

        $this->travel(2)->seconds();

        $result = reconcileTestCatalog(testCatalogSnapshot([testCatalogEntry()]));

        expect($result->created)->toBe(0)
            ->and($result->updated)->toBe(1)
            ->and(DB::table('models')->where('id', 'vendor/a')->value('created_at'))->toBe($createdAt);
    });

    it('clears metadata that disappeared from the upstream payload', function (): void {
        reconcileTestCatalog(testCatalogSnapshot([testCatalogEntry()]));

        $this->travel(2)->seconds();

        reconcileTestCatalog(testCatalogSnapshot([
            testCatalogEntry([
                'description' => null,
                'context_length' => null,
                'pricing' => null,
                'top_provider' => null,
            ]),
        ]));

        $row = DB::table('models')->where('id', 'vendor/a')->first();

        expect($row->description)->toBeNull()
            ->and($row->context_length)->toBeNull()
            ->and($row->pricing)->toBeNull()
            ->and($row->max_completion_tokens)->toBeNull()
            ->and($row->is_moderated)->toBeNull();
    });

    it('marks absent models upstream unavailable without deleting them', function (): void {
        reconcileTestCatalog(testCatalogSnapshot([
            testCatalogEntry(['id' => 'vendor/a']),
            testCatalogEntry(['id' => 'vendor/b']),
        ]));

        $seenAt = DB::table('models')->where('id', 'vendor/b')->value('last_seen_at');

        $this->travel(2)->seconds();

        $result = reconcileTestCatalog(testCatalogSnapshot([testCatalogEntry(['id' => 'vendor/a'])]));

        $row = DB::table('models')->where('id', 'vendor/b')->first();

        expect($result->unavailable)->toBe(1)
            ->and($row)->not->toBeNull()
            ->and($row->upstream_available)->toBeFalse()
            ->and($row->description)->toBe('A catalog model.')
            ->and($row->last_seen_at)->toBe($seenAt);

        expect($result->created)->toBe(0)
            ->and($result->updated)->toBe(1);
    });

    it('restores availability when an absent model reappears', function (): void {
        reconcileTestCatalog(testCatalogSnapshot([
            testCatalogEntry(['id' => 'vendor/a']),
            testCatalogEntry(['id' => 'vendor/b']),
        ]));

        $this->travel(2)->seconds();
        reconcileTestCatalog(testCatalogSnapshot([testCatalogEntry(['id' => 'vendor/a'])]));

        expect(DB::table('models')->where('id', 'vendor/b')->value('upstream_available'))->toBeFalse();

        $this->travel(2)->seconds();
        $result = reconcileTestCatalog(testCatalogSnapshot([
            testCatalogEntry(['id' => 'vendor/a']),
            testCatalogEntry(['id' => 'vendor/b']),
        ]));

        expect($result->updated)->toBe(2)
            ->and(DB::table('models')->where('id', 'vendor/b')->value('upstream_available'))->toBeTrue();
    });

    it('marks legacy rows upstream unavailable while retaining their metadata', function (): void {
        $legacy = LlmModel::factory()->create([
            'id' => 'legacy/model',
            'display_name' => 'Legacy Model',
            'upstream_available' => true,
        ]);

        reconcileTestCatalog(testCatalogSnapshot([testCatalogEntry(['id' => 'vendor/a'])]));

        $row = DB::table('models')->where('id', 'legacy/model')->first();

        expect($row)->not->toBeNull()
            ->and($row->upstream_available)->toBeFalse()
            ->and($row->display_name)->toBe('Legacy Model')
            ->and($row->last_seen_at)->toBeNull()
            ->and($row->synced_at)->not->toBeNull()
            ->and($legacy->fresh()->defaults)->toHaveCount(0);
    });

    it('preserves local lifecycle fields and role defaults', function (): void {
        $model = LlmModel::factory()->create([
            'id' => 'vendor/a',
            'display_name' => 'Old name',
            'deprecated_at' => '2026-01-01 00:00:00',
            'sunset_at' => '2030-01-01 00:00:00',
            'created_at' => '2026-01-01 00:00:00',
        ]);
        ModelDefault::factory()->create([
            'role' => 'orchestrator',
            'model_id' => 'vendor/a',
        ]);

        reconcileTestCatalog(testCatalogSnapshot([
            testCatalogEntry(['id' => 'vendor/a', 'name' => 'New name', 'expiration_date' => '2026-12-31']),
        ]));

        $row = DB::table('models')->where('id', 'vendor/a')->first();

        expect($row->display_name)->toBe('New name')
            ->and($row->deprecated_at)->toBe('2026-01-01 00:00:00')
            ->and($row->sunset_at)->toBe('2030-01-01 00:00:00')
            ->and($row->upstream_expiration_date)->toBe('2026-12-31')
            ->and($row->created_at)->toBe('2026-01-01 00:00:00')
            ->and($row->upstream_available)->toBeTrue();

        expect(DB::table('models_defaults')->where('role', 'orchestrator')->value('model_id'))->toBe('vendor/a')
            ->and($model->fresh()->isAvailable())->toBeTrue();
    });

    it('applies a shrink only when the confirmation snapshot matches', function (): void {
        foreach (['vendor/a', 'vendor/b', 'vendor/c', 'vendor/d'] as $id) {
            LlmModel::factory()->create(['id' => $id, 'upstream_available' => true]);
        }

        $snapshot = testCatalogSnapshot([testCatalogEntry(['id' => 'vendor/a'])]);

        $result = reconcileTestCatalog($snapshot, testCatalogSnapshot([testCatalogEntry(['id' => 'vendor/a'])]));

        expect($result->unavailable)->toBe(3)
            ->and(DB::table('models')->where('id', 'vendor/a')->value('upstream_available'))->toBeTrue()
            ->and(DB::table('models')->where('id', 'vendor/b')->value('upstream_available'))->toBeFalse();
    });

    it('rejects an unconfirmed shrink without writing', function (): void {
        foreach (['vendor/a', 'vendor/b', 'vendor/c', 'vendor/d'] as $id) {
            LlmModel::factory()->create(['id' => $id, 'upstream_available' => true]);
        }

        $snapshot = testCatalogSnapshot([testCatalogEntry(['id' => 'vendor/a'])]);

        expect(fn () => reconcileTestCatalog($snapshot, testCatalogSnapshot([
            testCatalogEntry(['id' => 'vendor/a']),
            testCatalogEntry(['id' => 'vendor/b']),
        ])))->toThrow(ModelCatalogSyncException::class, 'shrink was not confirmed');

        expect(DB::table('models')->where('upstream_available', true)->count())->toBe(4)
            ->and(DB::table('models')->where('id', 'vendor/a')->value('synced_at'))->toBeNull();
    });

    it('does not require confirmation at or below the shrink threshold', function (): void {
        $ids = [];

        for ($index = 0; $index < 10; $index++) {
            $ids[] = 'vendor/model-'.$index;
            LlmModel::factory()->create(['id' => 'vendor/model-'.$index, 'upstream_available' => true]);
        }

        $snapshot = testCatalogSnapshot(array_map(
            fn (string $id): array => testCatalogEntry(['id' => $id]),
            array_slice($ids, 0, 8),
        ));

        $result = testReconciler()->reconcile(
            fn (): ModelCatalogSnapshot => $snapshot,
            fn (): ModelCatalogSnapshot => throw new RuntimeException('confirmation must not be requested'),
        );

        expect($result->unavailable)->toBe(2);
    });

    it('rejects a stale snapshot without writing', function (): void {
        LlmModel::factory()->create([
            'id' => 'vendor/existing',
            'upstream_available' => true,
            'last_seen_at' => CarbonImmutable::now(),
            'synced_at' => CarbonImmutable::now()->addHour(),
        ]);

        $snapshot = testCatalogSnapshot([testCatalogEntry(['id' => 'vendor/new'])]);

        expect(fn () => reconcileTestCatalog($snapshot))
            ->toThrow(ModelCatalogSyncException::class, 'older than the last applied sync');

        expect(DB::table('models')->where('id', 'vendor/new')->exists())->toBeFalse()
            ->and(DB::table('models')->where('id', 'vendor/existing')->value('upstream_available'))->toBeTrue();
    });

    it('skips the sync when another run holds the lock', function (): void {
        $lock = Cache::lock('envai:model-catalog:test-lock', 60);
        expect($lock->get())->toBeTrue();

        try {
            $result = testReconciler()->reconcile(
                fn (): ModelCatalogSnapshot => throw new RuntimeException('fetch must not run'),
                fn (): ModelCatalogSnapshot => throw new RuntimeException('fetch must not run'),
            );

            expect($result->overlapping)->toBeTrue()
                ->and($result->created)->toBe(0)
                ->and(DB::table('models')->where('id', 'vendor/a')->exists())->toBeFalse();
        } finally {
            $lock->release();
        }
    });

    it('releases the lock when a sync fails', function (): void {
        LlmModel::factory()->create(['id' => 'vendor/existing', 'upstream_available' => true]);

        expect(fn () => reconcileTestCatalog(testCatalogSnapshot([
            testCatalogEntry(['id' => str_repeat('x', 300)]),
        ])))->toThrow(QueryException::class);

        $result = reconcileTestCatalog(testCatalogSnapshot([testCatalogEntry(['id' => 'vendor/new'])]));

        expect($result->overlapping)->toBeFalse()
            ->and(DB::table('models')->where('id', 'vendor/new')->exists())->toBeTrue();
    });

    it('rolls back the transaction when the upsert fails', function (): void {
        LlmModel::factory()->create(['id' => 'vendor/existing', 'upstream_available' => true]);

        $snapshot = testCatalogSnapshot([testCatalogEntry(['id' => str_repeat('x', 300)])]);

        expect(fn () => reconcileTestCatalog($snapshot))->toThrow(QueryException::class);

        $row = DB::table('models')->where('id', 'vendor/existing')->first();

        expect($row->upstream_available)->toBeTrue()
            ->and($row->synced_at)->toBeNull()
            ->and(DB::table('models')->where('id', str_repeat('x', 300))->exists())->toBeFalse();
    });
});
