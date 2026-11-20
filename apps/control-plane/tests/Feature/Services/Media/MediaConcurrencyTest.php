<?php

declare(strict_types=1);

use App\Actions\v1\Image\Generate;
use App\Jobs\AI\ProcessProviderWebhookEvent;
use App\Jobs\AI\SubmitSynchronousImageGeneration;
use App\Models\ApiKey;
use App\Models\Company;
use App\Models\MediaStorageObject;
use App\Models\Project;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Lifecycle\ProviderWebhookProcessor;
use App\Services\Media\GenerationPurgeService;
use App\Services\Media\MediaClock;
use App\Services\Media\MediaObjectJournal;
use App\Services\Media\MediaObjectReclaimer;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\Bus;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;
use Illuminate\Validation\ValidationException;
use Tests\Support\ConcurrentDatabaseWorker;

beforeEach(function (): void {
    $base = config('database.connections.pgsql');

    config([
        'database.connections.pgsql_secondary' => $base,
        'database.connections.pgsql_tertiary' => $base,
    ]);

    DB::purge('pgsql_secondary');
    DB::purge('pgsql_tertiary');

    DB::setDefaultConnection('pgsql_secondary');

    $this->ownedRequestIds = [];
    $this->ownedUploadIds = [];
    $this->ownedAttemptIds = [];
    $this->ownedProviderEventIds = [];
    $this->ownedJournalIds = [];

    $company = Company::factory()->create(['created_by_user_id' => null]);
    $this->mediaProject = Project::factory()->create(['company_id' => $company->getKey()]);
    $this->mediaApiKey = ApiKey::factory()->for($this->mediaProject)->create();
    $this->mediaCompany = $company;
    $this->mediaContext = ProjectContext::forJob(
        (string) $this->mediaProject->getKey(),
        (string) $this->mediaApiKey->getKey(),
        null,
    );
    $this->secondary = DB::connection('pgsql_secondary');
    $this->tertiary = DB::connection('pgsql_tertiary');
});

afterEach(function (): void {
    if (isset($this->secondary)) {
        foreach ([
            'media_storage_objects' => $this->ownedJournalIds,
            'image_generation_provider_events' => $this->ownedProviderEventIds,
            'image_generation_attempts' => $this->ownedAttemptIds,
            'image_generation_requests' => $this->ownedRequestIds,
            'image_uploads' => $this->ownedUploadIds,
        ] as $table => $ids) {
            if ($ids !== []) {
                $this->secondary->table($table)->whereIn('id', $ids)->delete();
            }
        }

        if (isset($this->mediaProject)) {
            $this->secondary->table('api_keys')->where('id', $this->mediaApiKey->getKey())->delete();
            $this->secondary->table('projects')->where('id', $this->mediaProject->getKey())->delete();
            $this->secondary->table('companies')->where('id', $this->mediaCompany->getKey())->delete();
        }
    }

    DB::setDefaultConnection('pgsql');
});

function concurrentId(string $prefix): string
{
    return $prefix.'conc'.strtolower(substr((string) Str::ulid(), 4));
}

it('keeps the webhook event unique across two independent connections', function (): void {
    $requestId = concurrentId('igr_');
    $attemptId = concurrentId('iga_');
    $firstEventId = concurrentId('ipe_');
    $secondEventId = concurrentId('ipe_');
    $this->ownedRequestIds[] = $requestId;
    $this->ownedAttemptIds[] = $attemptId;
    $this->ownedProviderEventIds[] = $firstEventId;
    $this->ownedProviderEventIds[] = $secondEventId;

    $this->secondary->table('image_generation_requests')->insert([
        'id' => $requestId,
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $this->mediaApiKey->getKey(),
        'model' => 'test/model',
        'status' => 'processing',
        'created_at' => now(),
        'updated_at' => now(),
        'expires_at' => now()->addHours(2),
    ]);

    $this->secondary->table('image_generation_attempts')->insert([
        'id' => $attemptId,
        'request_id' => $requestId,
        'attempt_number' => 1,
        'status' => 'processing',
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    $row = [
        'request_id' => $requestId,
        'attempt_id' => $attemptId,
        'provider' => 'replicate',
        'event_kind' => 'webhook',
        'payload_hash' => 'conc-hash',
        'status' => 'processing',
        'created_at' => now(),
        'updated_at' => now(),
    ];

    $this->secondary->table('image_generation_provider_events')->insert($row + ['id' => $firstEventId]);

    $threw = false;

    try {
        $this->tertiary->table('image_generation_provider_events')->insert($row + ['id' => $secondEventId]);
    } catch (QueryException) {
        $threw = true;
    }

    expect($threw)->toBeTrue();
    expect($this->tertiary->table('image_generation_provider_events')->where('payload_hash', 'conc-hash')->count())->toBe(1);
});

it('serializes the journal write against the reclaimer CAS with two connections', function (): void {
    $requestId = concurrentId('igr_');
    $journalId = concurrentId('mso_');
    $this->ownedRequestIds[] = $requestId;
    $this->ownedJournalIds[] = $journalId;

    $this->secondary->table('image_generation_requests')->insert([
        'id' => $requestId,
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $this->mediaApiKey->getKey(),
        'model' => 'test/model',
        'status' => 'succeeded',
        'created_at' => now(),
        'updated_at' => now(),
        'expires_at' => now()->addHours(2),
    ]);

    $this->secondary->table('media_storage_objects')->insert([
        'id' => $journalId,
        'object_kind' => 'generated_output',
        'scope_id' => $requestId,
        'request_id' => $requestId,
        'disk' => 'local',
        'object_key' => 'conc/'.$journalId.'.png',
        'delete_state' => MediaObjectJournal::STATE_PENDING,
        'write_token' => 'writer-token',
        'write_expires_at' => now()->addMinutes(5),
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    $journal = app(MediaObjectJournal::class);
    $stored = MediaStorageObject::query()->findOrFail($journalId);

    expect($journal->markWritten($stored, 'wrong-token', app(MediaClock::class)->now()))->toBeFalse();

    $this->secondary->table('media_storage_objects')->where('id', $journalId)->update([
        'delete_state' => MediaObjectJournal::STATE_DELETE_PENDING,
        'write_token' => null,
        'write_expires_at' => null,
        'reclaim_token' => 'reclaimer-token',
        'reclaim_expires_at' => now()->addMinutes(2),
        'delete_attempts' => 1,
        'updated_at' => now(),
    ]);

    expect($journal->markWritten($stored->fresh(), 'writer-token', app(MediaClock::class)->now()))->toBeFalse();
    expect($this->tertiary->table('media_storage_objects')->where('id', $journalId)->value('delete_state'))
        ->toBe(MediaObjectJournal::STATE_DELETE_PENDING);
});

it('does not purge an upload bound before the purge runs', function (): void {
    $requestId = concurrentId('igr_');
    $uploadId = concurrentId('upl_');
    $this->ownedRequestIds[] = $requestId;
    $this->ownedUploadIds[] = $uploadId;

    $this->secondary->table('image_generation_requests')->insert([
        'id' => $requestId,
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $this->mediaApiKey->getKey(),
        'model' => 'test/model',
        'status' => 'accepted',
        'created_at' => now(),
        'updated_at' => now(),
        'expires_at' => now()->addHours(2),
    ]);

    $this->secondary->table('image_uploads')->insert([
        'id' => $uploadId,
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $this->mediaApiKey->getKey(),
        'status' => 'ready',
        'disk' => 'local',
        'file_path' => 'conc/'.$uploadId.'.png',
        'mime_type' => 'image/png',
        'original_filename' => 'conc.png',
        'size' => 10,
        'created_at' => now()->subHours(3),
        'updated_at' => now()->subHours(3),
        'expires_at' => now()->subHour(),
        'request_id' => null,
    ]);

    $this->secondary->table('image_uploads')->where('id', $uploadId)->update([
        'request_id' => $requestId,
        'bound_at' => now(),
    ]);

    app(GenerationPurgeService::class)->purgeExpiredUploads();

    expect($this->tertiary->table('image_uploads')->where('id', $uploadId)->exists())->toBeTrue();
    expect($this->tertiary->table('image_uploads')->where('id', $uploadId)->value('request_id'))->toBe($requestId);
});

it('cannot bind an upload purged before the binding runs', function (): void {
    $uploadId = concurrentId('upl_');
    $this->ownedUploadIds[] = $uploadId;

    $this->secondary->table('image_uploads')->insert([
        'id' => $uploadId,
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $this->mediaApiKey->getKey(),
        'status' => 'ready',
        'disk' => 'local',
        'file_path' => 'conc/'.$uploadId.'.png',
        'mime_type' => 'image/png',
        'original_filename' => 'conc.png',
        'size' => 10,
        'created_at' => now()->subHours(3),
        'updated_at' => now()->subHours(3),
        'expires_at' => now()->subHour(),
        'request_id' => null,
    ]);

    $purged = app(GenerationPurgeService::class)->purgeExpiredUploads();

    expect($purged)->toBeGreaterThanOrEqual(1);
    expect($this->tertiary->table('image_uploads')->where('id', $uploadId)->exists())->toBeFalse();
});

it('fails publication and reclaims the tracked object when the parent is purged during an active write lease', function (): void {
    Storage::fake('local');

    $uploadId = concurrentId('upl_');
    $journalId = concurrentId('mso_');
    $this->ownedUploadIds[] = $uploadId;
    $this->ownedJournalIds[] = $journalId;
    $objectKey = 'conc/'.$journalId.'.enc';

    Storage::disk('local')->put($objectKey, 'ciphertext');

    $this->secondary->table('image_uploads')->insert([
        'id' => $uploadId,
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $this->mediaApiKey->getKey(),
        'status' => 'uploading',
        'disk' => 'local',
        'file_path' => $objectKey,
        'mime_type' => 'image/png',
        'original_filename' => 'conc.png',
        'size' => 10,
        'created_at' => now(),
        'updated_at' => now(),
        'expires_at' => now()->addHour(),
        'request_id' => null,
    ]);

    $this->secondary->table('media_storage_objects')->insert([
        'id' => $journalId,
        'object_kind' => 'staged_upload',
        'scope_id' => $uploadId,
        'request_id' => null,
        'disk' => 'local',
        'object_key' => $objectKey,
        'delete_state' => MediaObjectJournal::STATE_PENDING,
        'write_token' => 'writer-token',
        'write_expires_at' => now()->addMinutes(5),
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    $this->secondary->table('image_uploads')->where('id', $uploadId)->delete();

    $journal = app(MediaObjectJournal::class);
    $stored = MediaStorageObject::query()->findOrFail($journalId);

    expect($journal->markWritten($stored, 'writer-token', app(MediaClock::class)->now()))->toBeFalse();
    expect($this->tertiary->table('media_storage_objects')->where('id', $journalId)->value('delete_state'))
        ->toBe(MediaObjectJournal::STATE_PENDING);

    config()->set('envai.media.journal_pending_grace_seconds', 0);

    $this->secondary->table('media_storage_objects')->where('id', $journalId)->update([
        'write_expires_at' => now()->subMinute(),
        'updated_at' => now(),
    ]);

    expect(app(MediaObjectReclaimer::class)->reclaim(10))->toBe(1);
    expect($this->tertiary->table('media_storage_objects')->where('id', $journalId)->exists())->toBeFalse();
    Storage::disk('local')->assertMissing($objectKey);
});

it('does not drop a due journal row while another connection holds its row lock', function (): void {
    $journalId = concurrentId('mso_');
    $this->ownedJournalIds[] = $journalId;

    $this->secondary->table('media_storage_objects')->insert([
        'id' => $journalId,
        'object_kind' => 'generated_output',
        'scope_id' => 'iga_'.substr($journalId, 4),
        'request_id' => null,
        'disk' => 'local',
        'object_key' => 'conc/'.$journalId.'.enc',
        'delete_state' => MediaObjectJournal::STATE_PENDING,
        'write_token' => 'writer-token',
        'write_expires_at' => now()->subHours(2),
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    $this->tertiary->beginTransaction();

    try {
        $locked = $this->tertiary->table('media_storage_objects')->where('id', $journalId)->lockForUpdate()->first();
        expect($locked)->not->toBeNull();

        $reclaimed = app(MediaObjectReclaimer::class)->reclaim(10);
        expect($reclaimed)->toBe(0);
        expect($this->tertiary->table('media_storage_objects')->where('id', $journalId)->exists())->toBeTrue();
    } finally {
        $this->tertiary->commit();
    }

    $reclaimed = app(MediaObjectReclaimer::class)->reclaim(10);
    expect($reclaimed)->toBe(1);
    expect($this->tertiary->table('media_storage_objects')->where('id', $journalId)->exists())->toBeFalse();
});

it('makes the reclaimer take the upload lock before the journal and keep the object once the parent turns active', function (): void {
    Storage::fake('local');

    $requestId = concurrentId('igr_');
    $uploadId = concurrentId('upl_');
    $journalId = concurrentId('mso_');
    $this->ownedRequestIds[] = $requestId;
    $this->ownedUploadIds[] = $uploadId;
    $this->ownedJournalIds[] = $journalId;
    $objectKey = 'conc/'.$journalId.'.enc';

    Storage::disk('local')->put($objectKey, 'ciphertext');

    $this->secondary->table('image_uploads')->insert([
        'id' => $uploadId,
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $this->mediaApiKey->getKey(),
        'status' => 'ready',
        'disk' => 'local',
        'file_path' => $objectKey,
        'mime_type' => 'image/png',
        'original_filename' => 'conc.png',
        'size' => 10,
        'created_at' => now()->subHours(3),
        'updated_at' => now()->subHours(3),
        'expires_at' => now()->subMinute(),
        'request_id' => null,
    ]);

    $this->secondary->table('media_storage_objects')->insert([
        'id' => $journalId,
        'object_kind' => 'staged_upload',
        'scope_id' => $uploadId,
        'request_id' => null,
        'disk' => 'local',
        'object_key' => $objectKey,
        'delete_state' => MediaObjectJournal::STATE_WRITTEN,
        'write_token' => null,
        'write_expires_at' => null,
        'written_at' => now()->subHour(),
        'created_at' => now()->subHour(),
        'updated_at' => now()->subHour(),
    ]);

    $this->tertiary->beginTransaction();

    try {
        $this->tertiary->table('image_uploads')->where('id', $uploadId)->lockForUpdate()->first();

        $this->tertiary->table('image_generation_requests')->insert([
            'id' => $requestId,
            'project_id' => (string) $this->mediaProject->getKey(),
            'api_key_id' => (string) $this->mediaApiKey->getKey(),
            'model' => 'test/model',
            'status' => 'accepted',
            'created_at' => now(),
            'updated_at' => now(),
            'expires_at' => now()->addHours(2),
        ]);

        $this->tertiary->table('image_uploads')->where('id', $uploadId)->update([
            'request_id' => $requestId,
            'bound_at' => now(),
        ]);

        $this->tertiary->table('media_storage_objects')->where('id', $journalId)->update([
            'request_id' => $requestId,
            'updated_at' => now(),
        ]);

        $this->secondary->statement('SET lock_timeout = 200');

        expect(app(MediaObjectReclaimer::class)->reclaim(10))->toBe(0);
        expect($this->tertiary->table('media_storage_objects')->where('id', $journalId)->value('delete_state'))
            ->toBe(MediaObjectJournal::STATE_WRITTEN);

        $this->tertiary->commit();
    } finally {
        if ($this->tertiary->transactionLevel() > 0) {
            $this->tertiary->rollBack();
        }

        $this->secondary->statement('SET lock_timeout = 0');
    }

    expect(app(MediaObjectReclaimer::class)->reclaim(10))->toBe(0);

    $journal = $this->tertiary->table('media_storage_objects')->where('id', $journalId)->first();

    expect($journal)->not->toBeNull();
    expect($journal->request_id)->toBe($requestId);
    expect($journal->delete_state)->toBe(MediaObjectJournal::STATE_WRITTEN);
    expect($this->tertiary->table('image_uploads')->where('id', $uploadId)->value('request_id'))->toBe($requestId);
    Storage::disk('local')->assertExists($objectKey);
});

it('rejects generation admission after the reclaimer claims and removes the expired upload journal', function (): void {
    Storage::fake('local');
    Bus::fake();

    $uploadId = concurrentId('upl_');
    $journalId = concurrentId('mso_');
    $this->ownedUploadIds[] = $uploadId;
    $this->ownedJournalIds[] = $journalId;
    $objectKey = 'conc/'.$journalId.'.enc';

    Storage::disk('local')->put($objectKey, 'ciphertext');

    $this->secondary->table('image_uploads')->insert([
        'id' => $uploadId,
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $this->mediaApiKey->getKey(),
        'status' => 'ready',
        'disk' => 'local',
        'file_path' => $objectKey,
        'mime_type' => 'image/png',
        'original_filename' => 'conc.png',
        'size' => 10,
        'created_at' => now()->subHours(3),
        'updated_at' => now()->subHours(3),
        'expires_at' => now()->subMinute(),
        'request_id' => null,
    ]);

    $this->secondary->table('media_storage_objects')->insert([
        'id' => $journalId,
        'object_kind' => 'staged_upload',
        'scope_id' => $uploadId,
        'request_id' => null,
        'disk' => 'local',
        'object_key' => $objectKey,
        'delete_state' => MediaObjectJournal::STATE_WRITTEN,
        'write_token' => null,
        'write_expires_at' => null,
        'written_at' => now()->subHour(),
        'created_at' => now()->subHour(),
        'updated_at' => now()->subHour(),
    ]);

    expect(app(MediaObjectReclaimer::class)->reclaim(10))->toBe(1);
    expect($this->secondary->table('media_storage_objects')->where('id', $journalId)->exists())->toBeFalse();
    Storage::disk('local')->assertMissing($objectKey);

    $dto = new ImageGenerationRequestData(
        model: 'prunaai/p-image-edit',
        prompt: 'Edit this image',
        webhookUrl: 'https://example.com/webhook',
    );

    $payload = [
        'model' => 'prunaai/p-image-edit',
        'prompt' => 'Edit this image',
        'webhook_url' => 'https://example.com/webhook',
        'input_images' => [['type' => 'upload_id', 'payload' => $uploadId]],
    ];

    expect(fn () => app(Generate::class)->handle($dto, $payload, $this->mediaContext))
        ->toThrow(ValidationException::class);

    Bus::assertNotDispatched(SubmitSynchronousImageGeneration::class);
    expect($this->secondary->table('image_generation_requests')->where('id', 'like', 'igr_conc%')->count())->toBe(0);
    expect($this->secondary->table('image_uploads')->where('id', $uploadId)->value('request_id'))->toBeNull();
});

it('serializes ProcessProviderWebhookEvent claims across two independent connections', function (): void {
    $requestId = concurrentId('igr_');
    $attemptId = concurrentId('iga_');
    $eventId = concurrentId('ipe_');
    $this->ownedRequestIds[] = $requestId;
    $this->ownedAttemptIds[] = $attemptId;
    $this->ownedProviderEventIds[] = $eventId;

    $this->secondary->table('image_generation_requests')->insert([
        'id' => $requestId,
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $this->mediaApiKey->getKey(),
        'model' => 'google/nano-banana-2',
        'provider' => 'replicate',
        'provider_driver' => 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver',
        'model_driver' => 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2',
        'status' => 'processing',
        'current_attempt_id' => $attemptId,
        'submitted_at' => now(),
        'created_at' => now(),
        'updated_at' => now(),
        'expires_at' => now()->addHours(2),
    ]);

    $this->secondary->table('image_generation_attempts')->insert([
        'id' => $attemptId,
        'request_id' => $requestId,
        'attempt_number' => 1,
        'provider' => 'replicate',
        'model' => 'replicate/google/nano-banana-2',
        'canonical_model' => 'google/nano-banana-2',
        'provider_driver' => 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver',
        'model_driver' => 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2',
        'status' => 'submitted',
        'submitted_at' => now(),
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    $this->secondary->table('image_generation_provider_events')->insert([
        'id' => $eventId,
        'request_id' => $requestId,
        'attempt_id' => $attemptId,
        'provider' => 'replicate',
        'event_kind' => 'webhook',
        'payload_hash' => 'conc-claim-hash',
        'payload' => json_encode(['id' => 'job-conc', 'status' => 'failed', 'error' => 'boom'], JSON_THROW_ON_ERROR),
        'status' => 'queued',
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    DB::setDefaultConnection('pgsql_secondary');
    (new ProcessProviderWebhookEvent($eventId))->handle(app(ProviderWebhookProcessor::class));

    DB::setDefaultConnection('pgsql_tertiary');
    (new ProcessProviderWebhookEvent($eventId))->handle(app(ProviderWebhookProcessor::class));

    expect($this->tertiary->table('image_generation_provider_events')->where('id', $eventId)->value('status'))->toBe('accepted')
        ->and($this->tertiary->table('image_generation_requests')->where('id', $requestId)->value('status'))->toBe('failed')
        ->and($this->tertiary->table('media_billing_aggregates')->where('project_id', (string) $this->mediaProject->getKey())->where('api_key_id', (string) $this->mediaApiKey->getKey())->value('unknown_observations'))->toBe(1);

    $this->secondary->table('media_billing_aggregates')
        ->where('project_id', (string) $this->mediaProject->getKey())
        ->where('api_key_id', (string) $this->mediaApiKey->getKey())
        ->delete();
});

it('claims a webhook in top-down order without deadlocking a callback that holds the request lock', function (): void {
    $requestId = concurrentId('igr_');
    $attemptId = concurrentId('iga_');
    $eventId = concurrentId('ipe_');
    $this->ownedRequestIds[] = $requestId;
    $this->ownedAttemptIds[] = $attemptId;
    $this->ownedProviderEventIds[] = $eventId;

    $this->secondary->table('image_generation_requests')->insert([
        'id' => $requestId,
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $this->mediaApiKey->getKey(),
        'model' => 'google/nano-banana-2',
        'provider' => 'replicate',
        'provider_driver' => 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver',
        'model_driver' => 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2',
        'status' => 'processing',
        'current_attempt_id' => $attemptId,
        'submitted_at' => now(),
        'created_at' => now(),
        'updated_at' => now(),
        'expires_at' => now()->addHours(2),
    ]);

    $this->secondary->table('image_generation_attempts')->insert([
        'id' => $attemptId,
        'request_id' => $requestId,
        'attempt_number' => 1,
        'provider' => 'replicate',
        'model' => 'replicate/google/nano-banana-2',
        'canonical_model' => 'google/nano-banana-2',
        'provider_driver' => 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver',
        'model_driver' => 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2',
        'status' => 'submitted',
        'submitted_at' => now(),
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    $this->secondary->table('image_generation_provider_events')->insert([
        'id' => $eventId,
        'request_id' => $requestId,
        'attempt_id' => $attemptId,
        'provider' => 'replicate',
        'event_kind' => 'webhook',
        'payload_hash' => 'conc-lock-order-hash',
        'payload' => json_encode(['id' => 'job-conc-lock', 'status' => 'failed', 'error' => 'boom'], JSON_THROW_ON_ERROR),
        'status' => 'queued',
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    $workers = [];

    try {
        $this->tertiary->beginTransaction();
        $lockedRequest = $this->tertiary->table('image_generation_requests')->where('id', $requestId)->lockForUpdate()->first();
        expect($lockedRequest)->not->toBeNull();

        $worker = ConcurrentDatabaseWorker::start([
            'operation' => 'webhook-claim',
            'event_id' => $eventId,
        ]);
        $workers[] = $worker;
        ConcurrentDatabaseWorker::waitForLockWaiters([$worker]);

        $lockedAttempt = $this->tertiary->table('image_generation_attempts')->where('id', $attemptId)->lockForUpdate()->first();
        $lockedEvent = $this->tertiary->table('image_generation_provider_events')->where('id', $eventId)->lockForUpdate()->first();

        expect($lockedAttempt)->not->toBeNull()
            ->and($lockedEvent)->not->toBeNull();

        $this->tertiary->commit();
        $worker->wait();

        expect($worker->exitCode())->toBe(0)
            ->and($worker->result())->toBe('success')
            ->and($this->tertiary->table('image_generation_provider_events')->where('id', $eventId)->value('status'))->toBe('accepted')
            ->and($this->tertiary->table('image_generation_requests')->where('id', $requestId)->value('status'))->toBe('failed');
    } finally {
        foreach ($workers as $worker) {
            $worker->cleanup();
        }

        if ($this->tertiary->transactionLevel() > 0) {
            $this->tertiary->rollBack();
        }

        $this->secondary->table('media_billing_aggregates')
            ->where('project_id', (string) $this->mediaProject->getKey())
            ->where('api_key_id', (string) $this->mediaApiKey->getKey())
            ->delete();
    }
});
