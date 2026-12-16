<?php

declare(strict_types=1);

use App\Actions\v1\Image\Generate;
use App\Jobs\AI\SubmitSynchronousImageGeneration;
use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\MediaStorageObject;
use App\Models\User;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Exceptions\UploadRehydrationException;
use App\Services\AI\Helpers\DtoRehydrationHelper;
use App\Services\Media\Contracts\MediaKeyStore;
use App\Services\Media\MediaObjectJournal;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\Bus;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;
use Illuminate\Testing\TestResponse;
use Illuminate\Validation\ValidationException;
use Tests\Support\FailingStagingDeleteMediaKeyStore;
use Tests\Support\InMemoryMediaKeyStore;
use Tests\Support\InteractsWithMediaTenancy;

uses(InteractsWithMediaTenancy::class);

beforeEach(function (): void {
    Storage::fake('local');
    config()->set('envai.media.encryption_enabled', true);
    config()->set('filesystems.default', 'local');
    config()->set('envai.media.storage_prefix', 'media/v1/local');

    $this->keys = new InMemoryMediaKeyStore;
    app()->instance(MediaKeyStore::class, $this->keys);

    $this->user = User::factory()->create();
    $this->prepareMediaProject($this->user);

    $this->upload = function (string $name): ImageUploadRecord {
        $response = $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image($name, 50, 50),
        ]);

        $response->assertStatus(201);

        return ImageUploadRecord::query()->findOrFail($response->json('data.id'));
    };

    Http::fake([
        'api.replicate.com/*' => Http::response([
            'id' => 'pred_'.bin2hex(random_bytes(4)),
            'status' => 'starting',
            'version' => 'prunaai/p-image-edit',
        ], 201),
    ]);
});

function generateWithUploadIds(string $uploadId, int $times = 1): TestResponse
{
    return test()->postJson('/api/v1/images/generations', [
        'model' => 'prunaai/p-image-edit',
        'prompt' => 'Edit this image',
        'webhook_url' => 'https://example.com/webhook',
        'input_images' => array_fill(0, $times, ['type' => 'upload_id', 'payload' => $uploadId]),
    ]);
}

it('binds each referenced upload once and rewraps its data key under the generation key', function (): void {
    $upload = ($this->upload)('bind-once.png');

    $response = generateWithUploadIds((string) $upload->getKey());

    $response->assertStatus(202);

    $record = ImageGenerationRequestRecord::query()->latest('created_at')->firstOrFail();
    $upload->refresh();

    expect($upload->request_id)->toBe((string) $record->getKey());
    expect($upload->bound_at)->not->toBeNull();
    expect($upload->encryption_envelope['wrapped_key'])->toBeString();

    expect($this->keys->has('generation:'.$record->getKey()))->toBeTrue();
    expect($this->keys->has('upload:'.$upload->getKey()))->toBeFalse();

    $journal = MediaStorageObject::query()
        ->where('object_kind', 'staged_upload')
        ->where('scope_id', (string) $upload->getKey())
        ->firstOrFail();

    expect($journal->request_id)->toBe((string) $record->getKey());
    expect(Storage::disk('local')->exists($upload->file_path))->toBeTrue();
    expect($upload->file_path)->toContain('original.enc');
    expect($record->expires_at->timestamp - $record->created_at->timestamp)->toBe(7200);
});

it('requires a covered staging journal for the same project and preserves its identity through bind', function (): void {
    config(['envai.media.synthetic_writer_epoch' => true, 'envai.media.encryption_enabled' => false]);
    $projectId = $this->mediaProject->getKey();
    DB::table('media_writer_epochs')->insert(['project_id' => $projectId, 'covered_from_birth' => true]);
    $service = app(MediaObjectJournal::class);
    [$upload, $journal] = $service->reserveUpload($projectId, fn () => ImageUploadRecord::factory()->create([
        'project_id' => $projectId,
        'status' => ImageUploadRecord::STATUS_UPLOADING,
        'disk' => 'local',
        'file_path' => 'media/v1/local/uploads/bind/original',
        'expires_at' => now()->addHour(),
    ]));
    $journal->forceFill(['send_state' => MediaObjectJournal::SEND_TERMINAL])->save();
    expect($service->markWritten($journal, $journal->write_token, now()))->toBeTrue();
    $upload->update(['status' => ImageUploadRecord::STATUS_READY]);
    Storage::disk('local')->put($upload->file_path, base64_decode(validPngBase64()));
    DB::beginTransaction();
    DB::table('pending_media_removals')->where('media_storage_object_id', $journal->getKey())->delete();
    generateWithUploadIds($upload->getKey())->assertStatus(422);
    Http::assertNothingSent();
    DB::rollBack();
    generateWithUploadIds($upload->getKey())->assertStatus(202);
    expect($journal->fresh()->request_id)->toBe($upload->fresh()->request_id)->not->toBeNull()
        ->and(DB::table('pending_media_removals')->sole()->media_storage_object_id)->toBe($journal->getKey());
});

it('deduplicates duplicate upload_id references to one binding', function (): void {
    $upload = ($this->upload)('duplicate.png');

    generateWithUploadIds((string) $upload->getKey(), times: 2)->assertStatus(202);

    $upload->refresh();

    expect($upload->request_id)->not->toBeNull();
    expect(MediaStorageObject::query()->where('scope_id', (string) $upload->getKey())->count())->toBe(1);
});

it('rejects a second generation referencing an already bound upload before provider transport', function (): void {
    $upload = ($this->upload)('owned.png');

    generateWithUploadIds((string) $upload->getKey())->assertStatus(202);

    Http::fake();

    generateWithUploadIds((string) $upload->getKey())->assertStatus(422);

    Http::assertNothingSent();
    expect(ImageGenerationRequestRecord::query()->count())->toBe(1);
});

it('rejects an upload from another project with the same creator before provider transport', function (): void {
    $foreignProject = $this->createProject($this->mediaProject->company, 'Foreign media project');
    [$foreignKey, $foreignToken] = $this->projectKey($foreignProject, $this->user);
    $this->useMediaToken($foreignToken);
    $upload = ($this->upload)('foreign.png');

    $this->useMediaToken($this->mediaToken);
    Http::fake();

    generateWithUploadIds((string) $upload->getKey())->assertUnprocessable();

    Http::assertNothingSent();
    expect($upload->refresh()->project_id)->toBe((string) $foreignProject->getKey())
        ->and($upload->refresh()->api_key_id)->toBe((string) $foreignKey->getKey())
        ->and($upload->refresh()->request_id)->toBeNull();
});

it('rejects a not ready upload before provider transport', function (): void {
    $upload = ($this->upload)('not-ready.png');
    $upload->update(['status' => ImageUploadRecord::STATUS_UPLOADING]);

    Http::fake();

    generateWithUploadIds((string) $upload->getKey())->assertStatus(422);

    Http::assertNothingSent();
});

it('rejects an expired upload before provider transport', function (): void {
    $upload = ($this->upload)('expired.png');
    $upload->update(['expires_at' => now()->subHour()]);

    Http::fake();

    generateWithUploadIds((string) $upload->getKey())->assertStatus(422);

    Http::assertNothingSent();
});

it('rolls back the whole admission, keeping valid uploads unbound and removing the generation key', function (): void {
    $existing = new ImageGenerationRequestRecord;
    $existing->id = (new ImageGenerationRequestRecord)->newUniqueId();
    $existing->model = 'prunaai/p-image-edit';
    $this->assignMediaGenerationScope($existing, $this->user);
    $existing->save();

    $valid = ($this->upload)('valid.png');
    $bound = ($this->upload)('already-bound.png');
    $bound->update(['request_id' => (string) $existing->getKey(), 'bound_at' => now()]);

    Http::fake();

    $response = test()->postJson('/api/v1/images/generations', [
        'model' => 'prunaai/p-image-edit',
        'prompt' => 'Edit this image',
        'webhook_url' => 'https://example.com/webhook',
        'input_images' => [
            ['type' => 'upload_id', 'payload' => (string) $valid->getKey()],
            ['type' => 'upload_id', 'payload' => (string) $bound->getKey()],
        ],
    ]);

    $response->assertStatus(422);
    Http::assertNothingSent();

    expect($valid->refresh()->request_id)->toBeNull();
    expect($this->keys->has('upload:'.$valid->getKey()))->toBeTrue();

    foreach ($this->keys->keyIds() as $keyId) {
        expect(str_starts_with($keyId, 'generation:'))->toBeFalse();
    }
});

it('keeps the generation valid when the post commit staging key delete fails', function (): void {
    $failing = new FailingStagingDeleteMediaKeyStore;
    app()->instance(MediaKeyStore::class, $failing);

    $upload = ($this->upload)('post-commit.png');

    generateWithUploadIds((string) $upload->getKey())->assertStatus(202);

    $record = ImageGenerationRequestRecord::query()->latest('created_at')->firstOrFail();

    expect($upload->refresh()->request_id)->toBe((string) $record->getKey());
    expect($failing->has('generation:'.$record->getKey()))->toBeTrue();
    expect($failing->has('upload:'.$upload->getKey()))->toBeTrue();
});

it('binds a singular input upload and rehydrates it', function (): void {
    $input = ($this->upload)('singular-input.png');

    $response = test()->postJson('/api/v1/images/generations', [
        'model' => 'flux/flux-kontext',
        'prompt' => 'Edit this image',
        'webhook_url' => 'https://example.com/webhook',
        'input_image' => ['type' => 'upload_id', 'payload' => (string) $input->getKey()],
    ]);

    $response->assertStatus(202);

    $record = ImageGenerationRequestRecord::query()->latest('created_at')->firstOrFail();

    expect($input->refresh()->request_id)->toBe((string) $record->getKey());

    $payload = [
        'prompt' => 'Edit this image',
        'input_image' => ['type' => 'upload_id', 'payload' => (string) $input->getKey(), 'mime_type' => 'image/png'],
    ];

    $dto = app(DtoRehydrationHelper::class)->buildDto('flux/flux-kontext', $payload, $payload, null, (string) $record->getKey());

    expect($dto->inputImage)->not->toBeNull();
});

it('fails closed when the generation key is gone on queued rehydration', function (): void {
    $upload = ($this->upload)('missing-generation-key.png');

    generateWithUploadIds((string) $upload->getKey())->assertStatus(202);

    $record = ImageGenerationRequestRecord::query()->latest('created_at')->firstOrFail();

    $this->keys->delete('generation:'.$record->getKey());

    $payload = [
        'prompt' => 'Edit this image',
        'input_images' => [
            ['type' => 'upload_id', 'payload' => (string) $upload->getKey(), 'mime_type' => 'image/png'],
        ],
    ];

    expect(fn () => app(DtoRehydrationHelper::class)->buildDto('prunaai/p-image-edit', $payload, $payload, null, (string) $record->getKey()))
        ->toThrow(UploadRehydrationException::class);
});

it('removes the generation key when direct admission fails', function (): void {
    $existing = new ImageGenerationRequestRecord;
    $existing->id = (new ImageGenerationRequestRecord)->newUniqueId();
    $existing->model = 'prunaai/p-image-edit';
    $this->assignMediaGenerationScope($existing, $this->user);
    $existing->save();

    $upload = ($this->upload)('direct-bound.png');
    $upload->update(['request_id' => (string) $existing->getKey(), 'bound_at' => now()]);

    $dto = new ImageGenerationRequestData(
        model: 'prunaai/p-image-edit',
        prompt: 'Edit this image',
        webhookUrl: 'https://example.com/webhook',
    );

    $payload = [
        'model' => 'prunaai/p-image-edit',
        'prompt' => 'Edit this image',
        'webhook_url' => 'https://example.com/webhook',
        'input_images' => [
            ['type' => 'upload_id', 'payload' => (string) $upload->getKey()],
        ],
    ];

    expect(fn () => app(Generate::class)->handle($dto, $payload, $this->mediaProjectContext()))
        ->toThrow(ValidationException::class);

    foreach ($this->keys->keyIds() as $keyId) {
        expect(str_starts_with($keyId, 'generation:'))->toBeFalse();
    }
});

it('rehydrates a bound upload only for its own generation', function (): void {
    $upload = ($this->upload)('rehydrate.png');

    generateWithUploadIds((string) $upload->getKey())->assertStatus(202);

    $record = ImageGenerationRequestRecord::query()->latest('created_at')->firstOrFail();
    $upload->refresh();

    $helper = app(DtoRehydrationHelper::class);
    $payload = [
        'prompt' => 'Edit this image',
        'input_images' => [
            ['type' => 'upload_id', 'payload' => (string) $upload->getKey(), 'mime_type' => 'image/png'],
        ],
    ];

    $dto = $helper->buildDto('prunaai/p-image-edit', $payload, $payload, null, (string) $record->getKey());

    expect($dto->inputImages)->toHaveCount(1);
    expect($dto->inputImages[0]->payload)->not->toBe('');

    expect(fn () => $helper->buildDto('prunaai/p-image-edit', $payload, $payload, null, 'igr_01M2CE50Q2889Q2X9KHTSEB1VB'))
        ->toThrow(UploadRehydrationException::class);
});

it('rehydrates and keeps an aged bound upload whose staging deadline passed', function (): void {
    $upload = ($this->upload)('aged.png');

    generateWithUploadIds((string) $upload->getKey())->assertStatus(202);

    $record = ImageGenerationRequestRecord::query()->latest('created_at')->firstOrFail();
    $upload->refresh();
    $upload->update(['expires_at' => now()->subHour()]);

    $payload = [
        'prompt' => 'Edit this image',
        'input_images' => [
            ['type' => 'upload_id', 'payload' => (string) $upload->getKey(), 'mime_type' => 'image/png'],
        ],
    ];

    $dto = app(DtoRehydrationHelper::class)->buildDto('prunaai/p-image-edit', $payload, $payload, null, (string) $record->getKey());

    expect($dto->inputImages)->toHaveCount(1);
    expect($dto->inputImages[0]->payload)->not->toBe('');

    $this->artisan('envai:prune-expired-artifacts')->assertExitCode(0);

    expect(ImageUploadRecord::query()->find($upload->getKey()))->not->toBeNull();
    expect(Storage::disk('local')->exists($upload->file_path))->toBeTrue();
});

it('discards the after-commit staging delete and dispatch when an outer transaction rolls back', function (): void {
    Bus::fake();

    $upload = ($this->upload)('outer-rollback.png');

    $dto = new ImageGenerationRequestData(
        model: 'prunaai/p-image-edit',
        prompt: 'Edit this image',
        webhookUrl: 'https://example.com/webhook',
    );

    $payload = [
        'model' => 'prunaai/p-image-edit',
        'prompt' => 'Edit this image',
        'webhook_url' => 'https://example.com/webhook',
        'input_images' => [
            ['type' => 'upload_id', 'payload' => (string) $upload->getKey()],
        ],
    ];

    try {
        DB::transaction(function () use ($dto, $payload): void {
            app(Generate::class)->handle($dto, $payload, $this->mediaProjectContext());

            throw new RuntimeException('outer rollback');
        });
    } catch (RuntimeException) {
    }

    expect($upload->refresh()->request_id)->toBeNull();
    expect($this->keys->has('upload:'.$upload->getKey()))->toBeTrue();
    Bus::assertNotDispatched(SubmitSynchronousImageGeneration::class);
});

it('rejects a generation when the staged upload journal row is missing before provider transport', function (): void {
    $upload = ($this->upload)('missing-journal.png');

    MediaStorageObject::query()
        ->where('object_kind', 'staged_upload')
        ->where('scope_id', (string) $upload->getKey())
        ->delete();

    Http::fake();

    generateWithUploadIds((string) $upload->getKey())->assertStatus(422);

    Http::assertNothingSent();
    expect(ImageGenerationRequestRecord::query()->count())->toBe(0);
    expect($upload->refresh()->request_id)->toBeNull();
    expect($this->keys->has('upload:'.$upload->getKey()))->toBeTrue();
});

it('rejects a generation when the staged upload journal is delete pending before provider transport', function (): void {
    $upload = ($this->upload)('delete-pending.png');

    $journal = MediaStorageObject::query()
        ->where('object_kind', 'staged_upload')
        ->where('scope_id', (string) $upload->getKey())
        ->firstOrFail();

    $journal->update([
        'delete_state' => MediaObjectJournal::STATE_DELETE_PENDING,
        'reclaim_token' => (string) Str::uuid(),
        'reclaim_expires_at' => now()->addMinutes(2),
        'next_attempt_at' => now(),
    ]);

    Http::fake();

    generateWithUploadIds((string) $upload->getKey())->assertStatus(422);

    Http::assertNothingSent();
    expect(ImageGenerationRequestRecord::query()->count())->toBe(0);
    expect($upload->refresh()->request_id)->toBeNull();
    expect($journal->refresh()->request_id)->toBeNull();
    expect($this->keys->has('upload:'.$upload->getKey()))->toBeTrue();
});

it('rejects a generation when the staged upload journal holds a live reclaim claim', function (): void {
    $upload = ($this->upload)('live-claim.png');

    $journal = MediaStorageObject::query()
        ->where('object_kind', 'staged_upload')
        ->where('scope_id', (string) $upload->getKey())
        ->firstOrFail();

    $journal->update([
        'delete_state' => MediaObjectJournal::STATE_WRITTEN,
        'reclaim_token' => (string) Str::uuid(),
        'reclaim_expires_at' => now()->addMinutes(2),
    ]);

    Http::fake();

    generateWithUploadIds((string) $upload->getKey())->assertStatus(422);

    Http::assertNothingSent();
    expect(ImageGenerationRequestRecord::query()->count())->toBe(0);
    expect($upload->refresh()->request_id)->toBeNull();
});

it('rejects a generation when the staged upload journal object key does not match the upload', function (): void {
    $upload = ($this->upload)('tampered-key.png');

    $journal = MediaStorageObject::query()
        ->where('object_kind', 'staged_upload')
        ->where('scope_id', (string) $upload->getKey())
        ->firstOrFail();

    $journal->update(['object_key' => 'media/v1/local/uploads/tampered.enc']);

    Http::fake();

    generateWithUploadIds((string) $upload->getKey())->assertStatus(422);

    Http::assertNothingSent();
    expect(ImageGenerationRequestRecord::query()->count())->toBe(0);
    expect($upload->refresh()->request_id)->toBeNull();
});

it('binds a staged upload journal whose reclaim claim already expired', function (): void {
    $upload = ($this->upload)('expired-claim.png');

    $journal = MediaStorageObject::query()
        ->where('object_kind', 'staged_upload')
        ->where('scope_id', (string) $upload->getKey())
        ->firstOrFail();

    $journal->update([
        'delete_state' => MediaObjectJournal::STATE_WRITTEN,
        'reclaim_token' => (string) Str::uuid(),
        'reclaim_expires_at' => now()->subMinute(),
    ]);

    generateWithUploadIds((string) $upload->getKey())->assertStatus(202);

    $record = ImageGenerationRequestRecord::query()->latest('created_at')->firstOrFail();

    expect($journal->refresh()->request_id)->toBe((string) $record->getKey());
    expect($upload->refresh()->request_id)->toBe((string) $record->getKey());
});

it('rejects a generation when the staged upload has more than one journal row', function (): void {
    $upload = ($this->upload)('duplicate-journal.png');

    stagedUploadJournal($upload, [
        'object_key' => $upload->file_path.'.second',
        'written_at' => now()->subMinute(),
    ]);

    Http::fake();

    generateWithUploadIds((string) $upload->getKey())->assertStatus(422);

    Http::assertNothingSent();
    expect(ImageGenerationRequestRecord::query()->count())->toBe(0);
    expect($upload->refresh()->request_id)->toBeNull();
});
