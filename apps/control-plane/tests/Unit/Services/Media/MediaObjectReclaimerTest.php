<?php

declare(strict_types=1);

use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\MediaStorageObject;
use App\Services\Media\MediaObjectJournal;
use App\Services\Media\MediaObjectReclaimer;
use Illuminate\Contracts\Filesystem\Filesystem;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;

beforeEach(function (): void {
    Storage::fake('local');
    config()->set('filesystems.default', 'local');
    config()->set('envai.media.journal_pending_grace_seconds', 900);
    config()->set('envai.media.journal_reclaim_lease_seconds', 120);
});

function managedJournal(array $overrides = []): MediaStorageObject
{
    return MediaStorageObject::query()->create(array_merge([
        'object_kind' => 'generated_output',
        'scope_id' => 'iga_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        'request_id' => null,
        'disk' => 'local',
        'object_key' => 'media/v1/local/generated/object.enc',
        'delete_state' => MediaObjectJournal::STATE_DELETE_PENDING,
        'write_token' => null,
        'write_expires_at' => null,
        'reclaim_token' => null,
        'reclaim_expires_at' => null,
        'written_at' => now()->subHour(),
    ], $overrides));
}

it('reclaims a delete pending object and removes the content free journal row', function (): void {
    Storage::disk('local')->put('media/v1/local/generated/object.enc', 'ciphertext');
    managedJournal();

    $reclaimed = app(MediaObjectReclaimer::class)->reclaim();

    expect($reclaimed)->toBe(1);
    expect(MediaStorageObject::query()->count())->toBe(0);
    Storage::disk('local')->assertMissing('media/v1/local/generated/object.enc');
});

it('fences a stale legacy absence result when compensation re-arms the original reservation', function (): void {
    $storage = Storage::disk('local');
    $request = ImageGenerationRequestRecord::factory()->create();
    $service = app(MediaObjectJournal::class);
    [$journal] = $service->reserveOutput('attempt', $request->getKey(), 'local');
    $request->delete();
    MediaStorageObject::query()->whereKey($journal->getKey())->update(['write_expires_at' => now()->subHour()]);

    $staleToken = null;
    $armed = false;
    $disk = Mockery::mock(Filesystem::class);
    $disk->shouldReceive('delete')->once()->with($journal->object_key)->andReturnFalse();
    $disk->shouldReceive('exists')->once()->with($journal->object_key)->andReturnUsing(function (string $key) use ($storage, $journal, $service, &$staleToken, &$armed): bool {
        $exists = $storage->exists($key);
        $staleToken = $journal->fresh()->reclaim_token;
        $storage->put($key, 'synthetic');
        $armed = $service->ensureLegacyIntent($journal, 'artifact_compensation_failed');

        return $exists;
    });
    Storage::shouldReceive('disk')->with('local')->andReturn($disk, $storage);

    $worker = app(MediaObjectReclaimer::class);
    expect($worker->reclaim())->toBe(0)
        ->and($staleToken)->toBeString()->not->toBeEmpty()
        ->and($armed)->toBeTrue();
    $retry = MediaStorageObject::query()->sole();
    expect($retry->getKey())->toBe($journal->getKey())
        ->and($retry->object_key)->toBe($journal->object_key)
        ->and($retry->delete_state)->toBe(MediaObjectJournal::STATE_DELETE_PENDING)
        ->and($retry->reclaim_token)->toBeNull()
        ->and($retry->reclaim_expires_at)->toBeNull()
        ->and($retry->next_attempt_at)->not->toBeNull()
        ->and($retry->delete_attempts)->toBe(0)
        ->and(DB::table('pending_media_removals')->count())->toBe(0);
    $storage->assertExists($journal->object_key);
    expect($worker->reclaim())->toBe(1)
        ->and(MediaStorageObject::query()->count())->toBe(0);
    $storage->assertMissing($journal->object_key);
});

it('keeps the journal row and backs off when the storage delete fails', function (): void {
    $disk = Mockery::mock(Filesystem::class);
    $disk->shouldReceive('delete')->once()->andThrow(new RuntimeException('s3 unavailable'));
    Storage::shouldReceive('disk')->with('local')->andReturn($disk);

    $journal = managedJournal();

    $reclaimed = app(MediaObjectReclaimer::class)->reclaim();

    expect($reclaimed)->toBe(0);

    $row = MediaStorageObject::query()->findOrFail($journal->getKey());
    expect($row->delete_state)->toBe(MediaObjectJournal::STATE_DELETE_PENDING);
    expect($row->delete_attempts)->toBe(1);
    expect($row->next_attempt_at)->not->toBeNull();
    expect($row->last_error_code)->toBe('object_delete_failed');
    expect($row->reclaim_token)->toBeNull();
});

it('does not reclaim a fresh pending reservation inside its write lease', function (): void {
    managedJournal([
        'delete_state' => MediaObjectJournal::STATE_PENDING,
        'write_token' => 'token',
        'write_expires_at' => now()->addMinutes(5),
        'written_at' => null,
    ]);

    expect(app(MediaObjectReclaimer::class)->reclaim())->toBe(0);
    expect(MediaStorageObject::query()->count())->toBe(1);
});

it('reclaims a pending reservation only after the lease plus safe grace has passed', function (): void {
    Storage::disk('local')->put('media/v1/local/generated/object.enc', 'ciphertext');
    $now = Carbon::parse('2026-10-20 10:00:00 UTC');
    DB::statement("create or replace function public.clock_timestamp() returns timestamptz language sql immutable as \$body\$ select timestamptz '2026-10-20 10:00:00+00' \$body\$");
    DB::statement('set local search_path = public, pg_catalog');

    managedJournal([
        'delete_state' => MediaObjectJournal::STATE_PENDING,
        'write_token' => 'token',
        'write_expires_at' => $now->copy()->subSeconds(899),
        'written_at' => null,
    ]);

    expect(app(MediaObjectReclaimer::class)->reclaim())->toBe(0);

    MediaStorageObject::query()->update(['write_expires_at' => $now->copy()->subSeconds(901)]);

    expect(app(MediaObjectReclaimer::class)->reclaim())->toBe(1);
    expect(MediaStorageObject::query()->count())->toBe(0);
});

it('does not steal a row that another reclaimer holds under a live claim', function (): void {
    managedJournal([
        'reclaim_token' => 'other-claimer',
        'reclaim_expires_at' => now()->addMinute(),
    ]);

    expect(app(MediaObjectReclaimer::class)->reclaim())->toBe(0);
    expect(MediaStorageObject::query()->count())->toBe(1);
});

it('does not reclaim a written object whose parent graph still exists', function (): void {
    $request = ImageGenerationRequestRecord::factory()->expiringAt(now()->addHour())->create();

    managedJournal([
        'request_id' => (string) $request->getKey(),
        'delete_state' => MediaObjectJournal::STATE_WRITTEN,
        'written_at' => now()->subHour(),
    ]);

    expect(app(MediaObjectReclaimer::class)->reclaim())->toBe(0);
    expect(MediaStorageObject::query()->count())->toBe(1);
});

it('does not let live parents, fresh reservations or backoff occupy the only reclaim slot', function (): void {
    $request = ImageGenerationRequestRecord::factory()->create();
    managedJournal(['request_id' => $request->getKey(), 'object_key' => 'live', 'next_attempt_at' => now()->subHour()]);
    managedJournal(['object_key' => 'waiting', 'next_attempt_at' => now()->addHour()]);
    managedJournal(['object_key' => 'fresh', 'delete_state' => MediaObjectJournal::STATE_PENDING, 'write_expires_at' => now()->addMinute()]);
    $due = managedJournal(['object_key' => 'due']);
    expect(app(MediaObjectReclaimer::class)->reclaim(1))->toBe(1)
        ->and($due->fresh())->toBeNull()
        ->and(MediaStorageObject::query()->count())->toBe(3);
});

it('reclaims a written object whose parent request no longer exists', function (): void {
    Storage::disk('local')->put('media/v1/local/generated/orphan.enc', 'ciphertext');

    managedJournal([
        'request_id' => 'igr_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        'object_key' => 'media/v1/local/generated/orphan.enc',
        'delete_state' => MediaObjectJournal::STATE_WRITTEN,
        'written_at' => now()->subHour(),
    ]);

    expect(app(MediaObjectReclaimer::class)->reclaim())->toBe(1);
    expect(MediaStorageObject::query()->count())->toBe(0);
    Storage::disk('local')->assertMissing('media/v1/local/generated/orphan.enc');
});

it('reclaims a written staged upload whose upload record was purged', function (): void {
    Storage::disk('local')->put('media/v1/local/uploads/orphan.enc', 'ciphertext');

    managedJournal([
        'object_kind' => 'staged_upload',
        'scope_id' => 'upl_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        'request_id' => null,
        'object_key' => 'media/v1/local/uploads/orphan.enc',
        'delete_state' => MediaObjectJournal::STATE_WRITTEN,
        'written_at' => now()->subHour(),
    ]);

    expect(app(MediaObjectReclaimer::class)->reclaim())->toBe(1);
    expect(MediaStorageObject::query()->count())->toBe(0);
});

it('does not reclaim a written staged upload bound to an active generation', function (): void {
    $request = ImageGenerationRequestRecord::factory()->expiringAt(now()->addHour())->create();

    $upload = ImageUploadRecord::factory()->create([
        'project_id' => $request->project_id,
        'api_key_id' => $request->api_key_id,
        'disk' => 'local',
        'file_path' => 'media/v1/local/uploads/bound/original.enc',
        'mime_type' => 'image/png',
        'size' => 10,
        'original_filename' => 'original.enc',
        'status' => ImageUploadRecord::STATUS_READY,
        'expires_at' => now()->addHour(),
        'request_id' => (string) $request->getKey(),
        'bound_at' => now(),
    ]);

    managedJournal([
        'object_kind' => 'staged_upload',
        'scope_id' => (string) $upload->getKey(),
        'request_id' => (string) $request->getKey(),
        'delete_state' => MediaObjectJournal::STATE_WRITTEN,
        'written_at' => now()->subHour(),
    ]);

    expect(app(MediaObjectReclaimer::class)->reclaim())->toBe(0);
    expect(MediaStorageObject::query()->count())->toBe(1);
});

it('does not reclaim a written staged upload bound to an active generation when the journal link lagged', function (): void {
    $request = ImageGenerationRequestRecord::factory()->expiringAt(now()->addHour())->create();

    $upload = ImageUploadRecord::factory()->create([
        'project_id' => $request->project_id,
        'api_key_id' => $request->api_key_id,
        'disk' => 'local',
        'file_path' => 'media/v1/local/uploads/lagging/original.enc',
        'mime_type' => 'image/png',
        'size' => 10,
        'original_filename' => 'original.enc',
        'status' => ImageUploadRecord::STATUS_READY,
        'expires_at' => now()->subHour(),
        'request_id' => (string) $request->getKey(),
        'bound_at' => now(),
    ]);

    managedJournal([
        'object_kind' => 'staged_upload',
        'scope_id' => (string) $upload->getKey(),
        'request_id' => null,
        'delete_state' => MediaObjectJournal::STATE_WRITTEN,
        'written_at' => now()->subHour(),
    ]);

    expect(app(MediaObjectReclaimer::class)->reclaim())->toBe(0);
    expect(MediaStorageObject::query()->count())->toBe(1);
});

it('never reclaims a pending reservation bound to an active generation even after grace', function (): void {
    $request = ImageGenerationRequestRecord::factory()->expiringAt(now()->addHour())->create();

    managedJournal([
        'object_kind' => 'staged_upload',
        'request_id' => (string) $request->getKey(),
        'scope_id' => (string) $request->getKey(),
        'delete_state' => MediaObjectJournal::STATE_PENDING,
        'write_token' => 'token',
        'write_expires_at' => now()->subHours(2),
    ]);

    expect(app(MediaObjectReclaimer::class)->reclaim())->toBe(0);
    expect(MediaStorageObject::query()->count())->toBe(1);
});

it('never reclaims a pending staged upload journal row while the upload is active', function (): void {
    $upload = ImageUploadRecord::factory()->create([
        'disk' => 'local',
        'file_path' => 'media/v1/local/uploads/live/original.enc',
        'mime_type' => 'image/png',
        'size' => 10,
        'original_filename' => 'original.enc',
        'status' => ImageUploadRecord::STATUS_READY,
        'expires_at' => now()->addHour(),
    ]);

    managedJournal([
        'object_kind' => 'staged_upload',
        'scope_id' => (string) $upload->getKey(),
        'request_id' => null,
        'delete_state' => MediaObjectJournal::STATE_PENDING,
        'write_token' => 'token',
        'write_expires_at' => now()->subHours(2),
    ]);

    expect(app(MediaObjectReclaimer::class)->reclaim())->toBe(0);
    expect(MediaStorageObject::query()->count())->toBe(1);
});

it('reclaims a pending staged upload journal row once the upload expires', function (): void {
    Storage::disk('local')->put('media/v1/local/uploads/dead/original.enc', 'ciphertext');

    $upload = ImageUploadRecord::factory()->create([
        'disk' => 'local',
        'file_path' => 'media/v1/local/uploads/dead/original.enc',
        'mime_type' => 'image/png',
        'size' => 10,
        'original_filename' => 'original.enc',
        'status' => ImageUploadRecord::STATUS_UPLOADING,
        'expires_at' => now()->subHour(),
    ]);

    managedJournal([
        'object_kind' => 'staged_upload',
        'scope_id' => (string) $upload->getKey(),
        'request_id' => null,
        'disk' => 'local',
        'object_key' => 'media/v1/local/uploads/dead/original.enc',
        'delete_state' => MediaObjectJournal::STATE_PENDING,
        'write_token' => 'token',
        'write_expires_at' => now()->subHours(2),
    ]);

    expect(app(MediaObjectReclaimer::class)->reclaim())->toBe(1);
    expect(MediaStorageObject::query()->count())->toBe(0);
});
