<?php

declare(strict_types=1);

use App\Enums\CompanyRole;
use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\User;
use App\Services\AI\Enums\GenerationStatus;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;
use Tests\Support\InteractsWithMediaTenancy;

uses(RefreshDatabase::class, InteractsWithMediaTenancy::class);

function validPngBytes(): string
{
    return pack('H*', '89504E470D0A1A0A0000000D4948445200000001000000010802000000907753DE0000000C4944415408D76360F8CF000000020141018B36892B0000000049454E44AE426082');
}

describe('Image routes require authentication', function (): void {
    it('returns 401 for POST /images/generations without token', function (): void {
        $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'prompt' => 'A test prompt',
            'webhook_url' => 'https://example.com/webhook',
        ])
            ->assertUnauthorized()
            ->assertJsonPath('error.type', 'unauthenticated');
    });

    it('returns 401 for GET /images/generations/{record} without token', function (): void {
        $this->getJson('/api/v1/images/generations/igr_'.(string) Str::ulid())
            ->assertUnauthorized()
            ->assertJsonPath('error.type', 'unauthenticated');
    });

    it('returns 401 for POST /images/uploads without token', function (): void {
        $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('test.png', 100, 100),
        ])
            ->assertUnauthorized()
            ->assertJsonPath('error.type', 'unauthenticated');
    });

    it('returns 401 for GET /images/models without token', function (): void {
        $this->getJson('/api/v1/images/models')
            ->assertUnauthorized()
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});

describe('Image project sharing', function (): void {
    it('captures the active project key without attributing its creator', function (): void {
        Storage::fake('local');
        $creator = User::factory()->create();
        $this->prepareMediaProject($creator);

        $response = $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('project.png', 100, 100),
        ]);

        $response->assertCreated();
        $upload = ImageUploadRecord::query()->findOrFail($response->json('data.id'));

        expect($upload->project_id)->toBe((string) $this->mediaProject->getKey())
            ->and($upload->api_key_id)->toBe((string) $this->mediaApiKey->getKey())
            ->and($upload->created_by_user_id)->toBeNull();
    });

    it('shares generation reads across users and keys in the same project', function (): void {
        $creator = User::factory()->create();
        $collaborator = User::factory()->create();
        $this->prepareMediaProject($creator);
        $collaboratorKey = $this->useMediaProjectKey($this->mediaProject, $collaborator);
        $record = ImageGenerationRequestRecord::factory()->create([
            'project_id' => (string) $this->mediaProject->getKey(),
            'api_key_id' => (string) $this->mediaApiKey->getKey(),
            'created_by_user_id' => (string) $creator->getKey(),
            'status' => GenerationStatus::Accepted,
        ]);

        $this->getJson("/api/v1/images/generations/{$record->getKey()}")
            ->assertOk()
            ->assertJsonPath('data.id', (string) $record->getKey());

        expect($record->fresh()->api_key_id)->toBe((string) $this->mediaApiKey->getKey())
            ->and($record->fresh()->api_key_id)->not->toBe((string) $collaboratorKey->getKey());
    });

    it('keeps a generation readable after its key creator loses company membership', function (): void {
        $creator = User::factory()->create();
        $this->prepareMediaProject($creator);
        $membership = $this->addCompanyMember($this->mediaProject->company, $creator, CompanyRole::Admin);
        $record = ImageGenerationRequestRecord::factory()->create([
            'project_id' => (string) $this->mediaProject->getKey(),
            'api_key_id' => (string) $this->mediaApiKey->getKey(),
            'created_by_user_id' => (string) $creator->getKey(),
        ]);
        $membership->delete();

        $this->getJson("/api/v1/images/generations/{$record->getKey()}")
            ->assertOk()
            ->assertJsonPath('data.id', (string) $record->getKey());
    });

    it('hides generations in another project even when the creator and company are shared', function (): void {
        $creator = User::factory()->create();
        $this->prepareMediaProject($creator);
        $foreignProject = $this->createProject($this->mediaProject->company, 'Other project');
        $foreignKey = $this->useMediaProjectKey($foreignProject, $creator);
        $record = ImageGenerationRequestRecord::factory()->create([
            'project_id' => (string) $this->mediaProject->getKey(),
            'api_key_id' => (string) $this->mediaApiKey->getKey(),
            'created_by_user_id' => (string) $creator->getKey(),
        ]);

        $this->getJson("/api/v1/images/generations/{$record->getKey()}")
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });
});

describe('Image project boundaries', function (): void {
    it('rejects project, key, and creator fields in generation payloads', function (string $field): void {
        $this->prepareMediaProject();

        $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'prompt' => 'A test prompt',
            'webhook_url' => 'https://example.com/webhook',
            $field => 'forged-value',
        ])->assertUnprocessable()
            ->assertJsonPath('error.type', 'validation_error');

        expect(ImageGenerationRequestRecord::query()->count())->toBe(0);
    })->with(['project_id', 'api_key_id', 'created_by_user_id', 'user_id']);

    it('rejects ownership fields in upload payloads', function (): void {
        $this->prepareMediaProject();
        Storage::fake('local');

        $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('forged.png', 100, 100),
            'project_id' => 'forged-project',
            'api_key_id' => 'forged-key',
            'created_by_user_id' => 'forged-user',
        ])->assertUnprocessable()
            ->assertJsonPath('error.type', 'validation_error');

        expect(ImageUploadRecord::query()->count())->toBe(0);
    });

    it('rejects an upload from another project before provider transport', function (): void {
        Http::fake();
        Storage::fake('local');
        config()->set('envai.media.encryption_enabled', false);

        $creator = User::factory()->create();
        $this->prepareMediaProject($creator);
        $foreignProject = $this->createProject($this->mediaProject->company, 'Foreign upload project');
        [$foreignKey] = $this->projectKey($foreignProject, $creator);
        $binary = validPngBytes();
        Storage::disk('local')->put('uploads/foreign.png', $binary);
        $upload = ImageUploadRecord::factory()->create([
            'project_id' => (string) $foreignProject->getKey(),
            'api_key_id' => (string) $foreignKey->getKey(),
            'disk' => 'local',
            'file_path' => 'uploads/foreign.png',
            'mime_type' => 'image/png',
            'size' => strlen($binary),
            'original_filename' => 'foreign.png',
            'expires_at' => now()->addHour(),
        ]);
        stagedUploadJournal($upload);

        $this->postJson('/api/v1/images/generations', [
            'model' => 'prunaai/p-image-edit',
            'prompt' => 'Edit this image',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [['type' => 'upload_id', 'payload' => (string) $upload->getKey()]],
        ])->assertUnprocessable();

        Http::assertNothingSent();
        expect($upload->fresh()->request_id)->toBeNull();
    });

    it('accepts an upload shared by a different key in the same project', function (): void {
        Http::fake();
        Queue::fake();
        Storage::fake('local');
        config()->set('envai.media.encryption_enabled', false);

        $creator = User::factory()->create();
        $collaborator = User::factory()->create();
        $this->prepareMediaProject($creator);
        $uploadKey = $this->mediaApiKey;
        [$generationKey, $generationToken] = $this->projectKey($this->mediaProject, $collaborator);
        $uploaded = $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('shared.png', 100, 100),
        ]);
        $uploaded->assertCreated();
        $upload = ImageUploadRecord::query()->findOrFail($uploaded->json('data.id'));

        $this->useMediaToken($generationToken);
        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'prunaai/p-image-edit',
            'prompt' => 'Edit this image',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [['type' => 'upload_id', 'payload' => (string) $upload->getKey()]],
        ]);

        $response->assertAccepted();
        $generation = ImageGenerationRequestRecord::query()->findOrFail($response->json('data.id'));

        expect($upload->fresh()->api_key_id)->toBe((string) $uploadKey->getKey())
            ->and($generation->api_key_id)->toBe((string) $generationKey->getKey())
            ->and($upload->fresh()->project_id)->toBe((string) $generation->project_id);
    });

    it('rejects an expired upload in the same project', function (): void {
        Http::fake();
        Storage::fake('local');
        config()->set('envai.media.encryption_enabled', false);

        $this->prepareMediaProject();
        $binary = validPngBytes();
        Storage::disk('local')->put('uploads/expired.png', $binary);
        $upload = ImageUploadRecord::factory()->create([
            'project_id' => (string) $this->mediaProject->getKey(),
            'api_key_id' => (string) $this->mediaApiKey->getKey(),
            'disk' => 'local',
            'file_path' => 'uploads/expired.png',
            'mime_type' => 'image/png',
            'size' => strlen($binary),
            'original_filename' => 'expired.png',
            'expires_at' => now()->subHour(),
        ]);
        stagedUploadJournal($upload);

        $this->postJson('/api/v1/images/generations', [
            'model' => 'prunaai/p-image-edit',
            'prompt' => 'Edit this image',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [['type' => 'upload_id', 'payload' => (string) $upload->getKey()]],
        ])->assertUnprocessable();

        Http::assertNothingSent();
        expect(ImageGenerationRequestRecord::query()->count())->toBe(0);
    });
});

describe('Test receiver route', function (): void {
    it('is disabled outside local and testing environments', function (): void {
        app()->detectEnvironment(fn () => 'production');

        $response = $this->postJson('/api/v1/tests/images/generate', [
            'files' => [UploadedFile::fake()->image('photo.png', 100, 100)],
            'prompt' => 'A cat',
        ]);

        $response->assertNotFound();
    });
});
