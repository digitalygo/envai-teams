<?php

declare(strict_types=1);

use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\User;
use App\Services\AI\Enums\GenerationStatus;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;

uses(RefreshDatabase::class);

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
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });

    it('returns 401 for GET /images/generations/{record} without token', function (): void {
        $this->getJson('/api/v1/images/generations/igr_'.(string) Str::ulid())
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });

    it('returns 401 for POST /images/uploads without token', function (): void {
        $file = UploadedFile::fake()->image('test.png', 100, 100);

        $this->postJson('/api/v1/images/uploads', ['file' => $file])
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });

    it('returns 401 for GET /images/models without token', function (): void {
        $this->getJson('/api/v1/images/models')
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});

describe('Image upload ownership', function (): void {
    it('stores user_id on the upload record for the authenticated user', function (): void {
        Storage::fake('local');
        $user = User::factory()->create();

        $file = UploadedFile::fake()->image('owner.png', 100, 100);

        $response = $this->actingAs($user)->postJson('/api/v1/images/uploads', [
            'file' => $file,
        ]);

        $response->assertStatus(201);

        $record = ImageUploadRecord::query()->findOrFail($response->json('data.id'));

        expect($record->user_id)->toBe($user->getKey());
    });
});

describe('Image generation ownership', function (): void {
    it('lets the owner read their generation record', function (): void {
        $user = User::factory()->create();
        $record = ImageGenerationRequestRecord::factory()->create([
            'user_id' => $user->getKey(),
            'status' => GenerationStatus::Accepted,
        ]);

        $response = $this->actingAs($user)->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response
            ->assertOk()
            ->assertJsonPath('data.id', (string) $record->getKey())
            ->assertJsonPath('data.status', 'accepted');
    });

    it('returns 404 when another user reads a generation record', function (): void {
        $owner = User::factory()->create();
        $intruder = User::factory()->create();
        $record = ImageGenerationRequestRecord::factory()->create([
            'user_id' => $owner->getKey(),
        ]);

        $response = $this->actingAs($intruder)->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });

    it('returns 404 for legacy generation records without an owner', function (): void {
        $user = User::factory()->create();
        $record = ImageGenerationRequestRecord::factory()->create([
            'user_id' => null,
        ]);

        $response = $this->actingAs($user)->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });

    it('returns 404 for a non-existent generation record', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->getJson('/api/v1/images/generations/igr_'.(string) Str::ulid());

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });

    it('returns 422 when generating with an upload_id owned by another user', function (): void {
        Http::fake();
        Storage::fake('local');

        $user = User::factory()->create();
        $otherUser = User::factory()->create();

        $binary = validPngBytes();
        Storage::disk('local')->put('uploads/other-owner.png', $binary);

        $foreignUpload = ImageUploadRecord::factory()->create([
            'user_id' => $otherUser->getKey(),
            'disk' => 'local',
            'file_path' => 'uploads/other-owner.png',
            'mime_type' => 'image/png',
            'size' => strlen($binary),
            'original_filename' => 'other-owner.png',
            'expires_at' => now()->addDay(),
        ]);

        $response = $this->actingAs($user)->postJson('/api/v1/images/generations', [
            'model' => 'prunaai/p-image-edit',
            'prompt' => 'Edit this image',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                [
                    'type' => 'upload_id',
                    'payload' => (string) $foreignUpload->getKey(),
                ],
            ],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        $details = $response->json('error.details');
        expect($details['input_images.0.payload'])->toBe(['Upload record not found.']);

        expect(ImageGenerationRequestRecord::query()->count())->toBe(0);
    });

    it('returns 422 when generating with a legacy upload without an owner', function (): void {
        Http::fake();
        Storage::fake('local');

        $user = User::factory()->create();

        $binary = validPngBytes();
        Storage::disk('local')->put('uploads/legacy.png', $binary);

        $legacyUpload = ImageUploadRecord::factory()->create([
            'user_id' => null,
            'disk' => 'local',
            'file_path' => 'uploads/legacy.png',
            'mime_type' => 'image/png',
            'size' => strlen($binary),
            'original_filename' => 'legacy.png',
            'expires_at' => now()->addDay(),
        ]);

        $response = $this->actingAs($user)->postJson('/api/v1/images/generations', [
            'model' => 'prunaai/p-image-edit',
            'prompt' => 'Edit this image',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                [
                    'type' => 'upload_id',
                    'payload' => (string) $legacyUpload->getKey(),
                ],
            ],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        $details = $response->json('error.details');
        expect($details['input_images.0.payload'])->toBe(['Upload record not found.']);
    });

    it('returns 422 when generating with an expired upload owned by the user', function (): void {
        Http::fake();
        Storage::fake('local');

        $user = User::factory()->create();

        $binary = validPngBytes();
        Storage::disk('local')->put('uploads/expired-own.png', $binary);

        $expiredUpload = ImageUploadRecord::factory()->create([
            'user_id' => $user->getKey(),
            'disk' => 'local',
            'file_path' => 'uploads/expired-own.png',
            'mime_type' => 'image/png',
            'size' => strlen($binary),
            'original_filename' => 'expired-own.png',
            'expires_at' => now()->subHour(),
        ]);

        $response = $this->actingAs($user)->postJson('/api/v1/images/generations', [
            'model' => 'prunaai/p-image-edit',
            'prompt' => 'Edit this image',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                [
                    'type' => 'upload_id',
                    'payload' => (string) $expiredUpload->getKey(),
                ],
            ],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        $details = $response->json('error.details');
        expect($details['input_images.0.payload'])->toBe(['Upload record not found.']);

        expect(ImageGenerationRequestRecord::query()->count())->toBe(0);
    });

    it('accepts an upload owned by the user when generating', function (): void {
        Http::fake([
            'api.replicate.com/*' => Http::response([
                'id' => 'pred_'.Str::random(16),
                'status' => 'starting',
                'version' => 'prunaai/p-image-edit',
            ], 201),
        ]);
        Storage::fake('local');

        $user = User::factory()->create();

        $binary = validPngBytes();
        Storage::disk('local')->put('uploads/own-valid.png', $binary);

        $ownedUpload = ImageUploadRecord::factory()->create([
            'user_id' => $user->getKey(),
            'disk' => 'local',
            'file_path' => 'uploads/own-valid.png',
            'mime_type' => 'image/png',
            'size' => strlen($binary),
            'original_filename' => 'own-valid.png',
            'expires_at' => now()->addDay(),
        ]);
        stagedUploadJournal($ownedUpload);

        $response = $this->actingAs($user)->postJson('/api/v1/images/generations', [
            'model' => 'prunaai/p-image-edit',
            'prompt' => 'Edit this image',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                [
                    'type' => 'upload_id',
                    'payload' => (string) $ownedUpload->getKey(),
                ],
            ],
        ]);

        $response
            ->assertStatus(202)
            ->assertJsonPath('data.model', 'prunaai/p-image-edit');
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
