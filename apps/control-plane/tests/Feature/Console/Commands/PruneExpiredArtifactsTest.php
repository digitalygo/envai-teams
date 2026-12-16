<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationDeliveryEvent;
use App\Models\ImageGenerationProviderEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\MediaStorageObject;
use App\Models\Project;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\Media\Contracts\MediaKeyStore;
use App\Services\Media\GenerationPurgeService;
use App\Services\Media\MediaObjectJournal;
use App\Services\Media\MediaObjectReclaimer;
use App\Services\Media\StagedUploadService;
use Illuminate\Contracts\Filesystem\Filesystem;
use Illuminate\Support\Facades\Artisan;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Log;
use Illuminate\Support\Facades\Storage;
use Tests\Support\InMemoryMediaKeyStore;

beforeEach(function (): void {
    Storage::fake('local');
    config()->set('envai.media.encryption_enabled', false);

    $this->keys = new InMemoryMediaKeyStore;
    app()->instance(MediaKeyStore::class, $this->keys);
});

function scopedPurgeRequest(): ImageGenerationRequestRecord
{
    $project = Project::factory()->create();
    $apiKey = ApiKey::factory()->for($project)->create();
    $record = new ImageGenerationRequestRecord;
    $record->project_id = (string) $project->getKey();
    $record->api_key_id = (string) $apiKey->getKey();

    return $record;
}

function expiredRequest(string $status = 'succeeded'): ImageGenerationRequestRecord
{
    $record = scopedPurgeRequest();
    $record->model = 'test/model';
    $record->status = GenerationStatus::from($status);
    $record->expires_at = now()->subMinute();
    $record->save();

    return $record;
}

function journalFor(string $requestId, string $key, string $disk = 'local', string $state = MediaObjectJournal::STATE_WRITTEN): MediaStorageObject
{
    $journal = new MediaStorageObject;
    $journal->object_kind = 'generated_output';
    $journal->scope_id = $requestId;
    $journal->request_id = $requestId;
    $journal->disk = $disk;
    $journal->object_key = $key;
    $journal->delete_state = $state;
    $journal->written_at = now();
    $journal->save();

    return $journal;
}

it('hard-deletes the expired request graph and marks journals delete_pending even when the object survives', function (): void {
    $record = expiredRequest();
    $requestId = (string) $record->getKey();

    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = $requestId;
    $attempt->attempt_number = 1;
    $attempt->status = GenerationStatus::Succeeded;
    $attempt->save();

    $providerEvent = new ImageGenerationProviderEvent;
    $providerEvent->request_id = $requestId;
    $providerEvent->attempt_id = (string) $attempt->getKey();
    $providerEvent->provider = 'replicate';
    $providerEvent->event_kind = 'webhook';
    $providerEvent->payload_hash = 'hash';
    $providerEvent->payload = ['status' => 'succeeded'];
    $providerEvent->save();

    $delivery = new ImageGenerationDeliveryEvent;
    $delivery->request_id = $requestId;
    $delivery->event_name = 'image_generation_finalized';
    $delivery->target_url = 'https://example.com/webhook';
    $delivery->payload = ['status' => 'succeeded'];
    $delivery->save();

    Storage::disk('local')->put('media/v1/local/generations/orphan.enc', 'ciphertext');
    $journal = journalFor($requestId, 'media/v1/local/generations/orphan.enc');

    $this->keys->put(StagedUploadService::generationKeyId($requestId), random_bytes(32), now()->addHour());

    $mockDisk = Mockery::mock(Filesystem::class);
    $mockDisk->shouldReceive('delete')->andReturn(false);
    $mockDisk->shouldReceive('exists')->andReturn(true);

    Storage::shouldReceive('disk')->with('local')->andReturn($mockDisk);

    Artisan::call('envai:prune-expired-artifacts');
    Artisan::call('envai:reclaim-media-objects');

    expect(ImageGenerationRequestRecord::query()->find($requestId))->toBeNull();
    expect(ImageGenerationAttemptRecord::query()->find($attempt->getKey()))->toBeNull();
    expect(ImageGenerationProviderEvent::query()->find($providerEvent->getKey()))->toBeNull();
    expect(ImageGenerationDeliveryEvent::query()->find($delivery->getKey()))->toBeNull();
    expect($this->keys->has(StagedUploadService::generationKeyId($requestId)))->toBeFalse();

    $journal->refresh();
    expect($journal->delete_state)->toBe(MediaObjectJournal::STATE_DELETE_PENDING);
    expect($journal->delete_attempts)->toBe(1);
});

it('hard-deletes an encrypted expired webhook graph and its generation key', function (): void {
    config()->set('envai.media.encryption_enabled', true);

    $project = Project::factory()->create();
    $apiKey = ApiKey::factory()->for($project)->create();
    $requestId = (new ImageGenerationRequestRecord)->newUniqueId();
    $this->keys->put(StagedUploadService::generationKeyId($requestId), random_bytes(32), now()->addHour());

    $record = new ImageGenerationRequestRecord;
    $record->id = $requestId;
    $record->project_id = (string) $project->getKey();
    $record->api_key_id = (string) $apiKey->getKey();
    $record->model = 'test/model';
    $record->status = GenerationStatus::Succeeded;
    $record->expires_at = now()->subMinute();
    $record->save();

    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = $requestId;
    $attempt->attempt_number = 1;
    $attempt->status = GenerationStatus::Succeeded;
    $attempt->save();

    $providerEvent = new ImageGenerationProviderEvent;
    $providerEvent->request_id = $requestId;
    $providerEvent->attempt_id = (string) $attempt->getKey();
    $providerEvent->provider = 'replicate';
    $providerEvent->event_kind = 'webhook';
    $providerEvent->payload_hash = 'hash';
    $providerEvent->payload = ['status' => 'succeeded', 'secret_marker' => 'purge-encrypted-body-marker'];
    $providerEvent->save();

    $rawPayload = (string) DB::table('image_generation_provider_events')->where('id', $providerEvent->getKey())->value('payload');
    expect($rawPayload)->not->toContain('purge-encrypted-body-marker')
        ->and($providerEvent->fresh()->payload['secret_marker'])->toBe('purge-encrypted-body-marker');

    Artisan::call('envai:prune-expired-artifacts');

    expect(ImageGenerationRequestRecord::query()->find($requestId))->toBeNull()
        ->and(ImageGenerationProviderEvent::query()->find($providerEvent->getKey()))->toBeNull()
        ->and($this->keys->has(StagedUploadService::generationKeyId($requestId)))->toBeFalse();
});

it('reclaims a confirmed object and deletes its journal entry', function (): void {
    $record = expiredRequest();
    Storage::disk('local')->put('media/v1/local/generations/reclaim.enc', 'ciphertext');
    $journal = journalFor((string) $record->getKey(), 'media/v1/local/generations/reclaim.enc');

    Artisan::call('envai:prune-expired-artifacts');
    Artisan::call('envai:reclaim-media-objects');

    expect(Storage::disk('local')->exists('media/v1/local/generations/reclaim.enc'))->toBeFalse();
    expect(MediaStorageObject::query()->find($journal->getKey()))->toBeNull();
});

it('retains only the journal with bounded backoff metadata when the delete keeps failing', function (): void {
    $journal = journalFor('igr_01ARZ3NDEKTSV4RRFFQ69G5FAV', 'media/v1/local/generations/stuck.enc', state: MediaObjectJournal::STATE_DELETE_PENDING);

    $mockDisk = Mockery::mock(Filesystem::class);
    $mockDisk->shouldReceive('delete')->andReturn(false);
    $mockDisk->shouldReceive('exists')->andReturn(true);

    Storage::shouldReceive('disk')->with('local')->andReturn($mockDisk);

    Artisan::call('envai:reclaim-media-objects');

    $journal->refresh();
    expect($journal->delete_state)->toBe(MediaObjectJournal::STATE_DELETE_PENDING);
    expect($journal->delete_attempts)->toBe(1);
    expect($journal->last_attempt_at)->not->toBeNull();
    expect($journal->next_attempt_at)->not->toBeNull();
    expect($journal->last_error_code)->toBe('object_delete_failed');
});

it('isolates a per-row reclamation failure so the next row still completes', function (): void {
    $failing = journalFor('igr_01ARZ3NDEKTSV4RRFFQ69G5FAV', 'media/v1/local/generations/failing.enc', state: MediaObjectJournal::STATE_DELETE_PENDING);
    $succeeding = journalFor('igr_01ARZ3NDEKTSV4RRFFQ69G5FBW', 'media/v1/local/generations/succeeding.enc', state: MediaObjectJournal::STATE_DELETE_PENDING);

    Storage::disk('local')->put('media/v1/local/generations/succeeding.enc', 'ciphertext');

    $mockDisk = Mockery::mock(Filesystem::class);
    $mockDisk->shouldReceive('delete')->andReturnUsing(function (string $path): bool {
        if (str_contains($path, 'failing')) {
            throw new RuntimeException('storage unavailable');
        }

        return true;
    });
    $mockDisk->shouldReceive('exists')->andReturn(false);

    Storage::shouldReceive('disk')->with('local')->andReturn($mockDisk);

    Artisan::call('envai:reclaim-media-objects');

    expect(MediaStorageObject::query()->find($failing->getKey()))->not->toBeNull();
    expect(MediaStorageObject::query()->find($succeeding->getKey()))->toBeNull();
});

it('hard-deletes an expired unbound upload and its staging key', function (): void {
    Storage::disk('local')->put('media/v1/local/uploads/upl/original.enc', 'ciphertext');

    $upload = ImageUploadRecord::factory()->create([
        'disk' => 'local',
        'file_path' => 'media/v1/local/uploads/upl/original.enc',
        'mime_type' => 'image/png',
        'size' => 10,
        'original_filename' => 'original.enc',
        'status' => ImageUploadRecord::STATUS_READY,
        'expires_at' => now()->subMinute(),
    ]);

    $this->keys->put(StagedUploadService::stagingKeyId((string) $upload->getKey()), random_bytes(32), now()->addHour());

    Artisan::call('envai:prune-expired-artifacts');

    expect(ImageUploadRecord::query()->find($upload->getKey()))->toBeNull();
    expect($this->keys->has(StagedUploadService::stagingKeyId((string) $upload->getKey())))->toBeFalse();
});

it('cascades a bound upload and journals its object without an independent deadline', function (): void {
    $record = expiredRequest();
    $requestId = (string) $record->getKey();

    $upload = ImageUploadRecord::factory()->create([
        'project_id' => $record->project_id,
        'api_key_id' => $record->api_key_id,
        'request_id' => $requestId,
        'disk' => 'local',
        'file_path' => 'media/v1/local/uploads/bound/original.enc',
        'mime_type' => 'image/png',
        'size' => 10,
        'original_filename' => 'original.enc',
        'status' => ImageUploadRecord::STATUS_READY,
        'expires_at' => now()->subMinute(),
    ]);

    Storage::disk('local')->put('media/v1/local/uploads/bound/original.enc', 'ciphertext');
    journalFor($requestId, 'media/v1/local/uploads/bound/original.enc', state: MediaObjectJournal::STATE_PENDING);

    Artisan::call('envai:prune-expired-artifacts');

    expect(ImageGenerationRequestRecord::query()->find($requestId))->toBeNull();
    expect(ImageUploadRecord::query()->find($upload->getKey()))->toBeNull();
});

it('does not purge an active generation or an active staged upload', function (): void {
    $record = scopedPurgeRequest();
    $record->model = 'test/model';
    $record->status = GenerationStatus::Succeeded;
    $record->expires_at = now()->addHour();
    $record->save();

    $upload = ImageUploadRecord::factory()->create([
        'disk' => 'local',
        'file_path' => 'media/v1/local/uploads/active/original.enc',
        'mime_type' => 'image/png',
        'size' => 10,
        'original_filename' => 'original.enc',
        'status' => ImageUploadRecord::STATUS_READY,
        'expires_at' => now()->addHour(),
    ]);

    Artisan::call('envai:prune-expired-artifacts');

    expect(ImageGenerationRequestRecord::query()->find($record->getKey()))->not->toBeNull();
    expect(ImageUploadRecord::query()->find($upload->getKey()))->not->toBeNull();
});

it('emits only aggregate counts without content, keys or exception text', function (): void {
    $record = expiredRequest();
    journalFor((string) $record->getKey(), 'media/v1/local/generations/secret.enc');

    $this->keys->put(StagedUploadService::generationKeyId((string) $record->getKey()), random_bytes(32), now()->addHour());

    $exitCode = Artisan::call('envai:prune-expired-artifacts');
    $output = Artisan::output();

    expect($exitCode)->toBe(0);
    expect($output)->toContain('Purged 1 generation(s)');
    expect($output)->not->toContain('secret.enc');
    expect($output)->not->toContain('ciphertext');
    expect($output)->not->toContain('Exception');
});

it('keeps a bound upload out of the staging purge when a binding wins the race', function (): void {
    $record = scopedPurgeRequest();
    $record->model = 'test/model';
    $record->expires_at = now()->addHour();
    $record->save();

    $upload = ImageUploadRecord::factory()->create([
        'project_id' => $record->project_id,
        'api_key_id' => $record->api_key_id,
        'disk' => 'local',
        'file_path' => 'media/v1/local/uploads/raced/original.enc',
        'mime_type' => 'image/png',
        'size' => 10,
        'original_filename' => 'original.enc',
        'status' => ImageUploadRecord::STATUS_READY,
        'expires_at' => now()->subMinute(),
        'request_id' => (string) $record->getKey(),
        'bound_at' => now(),
    ]);

    app(GenerationPurgeService::class)->purgeExpiredUploads();

    expect(ImageUploadRecord::query()->find($upload->getKey()))->not->toBeNull();
});

it('reclaims due journal rows with skip locked semantics without overlapping another worker', function (): void {
    Storage::disk('local')->put('media/v1/local/generations/due.enc', 'ciphertext');
    $journal = journalFor('igr_01ARZ3NDEKTSV4RRFFQ69G5FAV', 'media/v1/local/generations/due.enc', state: MediaObjectJournal::STATE_DELETE_PENDING);

    $reclaimed = app(MediaObjectReclaimer::class)->reclaim(10);

    expect($reclaimed)->toBe(1);
    expect(MediaStorageObject::query()->find($journal->getKey()))->toBeNull();
});

it('reports a content-free deletion backlog warning', function (): void {
    Log::spy();

    $record = expiredRequest();
    $requestId = (string) $record->getKey();

    $journal = journalFor($requestId, 'generated/MARKER-OBJECT-KEY.png', disk: 'unconfigured-disk', state: MediaObjectJournal::STATE_DELETE_PENDING);
    $journal->delete_attempts = 4;
    $journal->next_attempt_at = now()->addHour();
    $journal->forceFill(['created_at' => now()->subHours(2), 'updated_at' => now()->subHours(2)])->save();

    Artisan::call('envai:reclaim-media-objects');

    $captured = null;

    Log::shouldHaveReceived('warning', [Mockery::on(function (string $message) use (&$captured): bool {
        $captured = $message;

        return $message === 'Media object reclamation backlog detected.';
    }), Mockery::on(function (array $context) use (&$captured): bool {
        $captured = $context;

        return ($context['deletion_backlog'] ?? 0) >= 1
            && ($context['oldest_overdue_bucket'] ?? null) === '1h_to_24h'
            && ($context['repeated_failures'] ?? 0) >= 1;
    })]);

    expect($captured)->not->toContain('MARKER-OBJECT-KEY');
    expect(array_keys((array) $captured))->toBe(['deletion_backlog', 'oldest_overdue_bucket', 'repeated_failures']);
});

it('flips written journals to delete_pending during graph purge', function (): void {
    $record = expiredRequest();
    $journal = journalFor((string) $record->getKey(), 'media/v1/local/generations/written.enc', state: MediaObjectJournal::STATE_WRITTEN);

    Artisan::call('envai:prune-expired-artifacts');

    $journal->refresh();
    expect($journal->delete_state)->toBe(MediaObjectJournal::STATE_DELETE_PENDING);
    expect($journal->next_attempt_at)->not->toBeNull();
});

it('never overwrites a pending in-flight writer state during graph purge', function (): void {
    $record = expiredRequest();
    $journal = journalFor((string) $record->getKey(), 'media/v1/local/generations/inflight.enc', state: MediaObjectJournal::STATE_PENDING);

    MediaStorageObject::query()->whereKey($journal->getKey())->update([
        'write_token' => 'live-writer-token',
        'write_expires_at' => now()->addMinutes(5),
    ]);

    Artisan::call('envai:prune-expired-artifacts');

    $journal->refresh();
    expect($journal->delete_state)->toBe(MediaObjectJournal::STATE_PENDING);
    expect($journal->write_token)->toBe('live-writer-token');
    expect($journal->write_expires_at)->not->toBeNull();
    expect($journal->reclaim_token)->toBeNull();
});
