<?php

declare(strict_types=1);

use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\MediaStorageObject;
use App\Models\User;
use App\Services\AI\Enums\GenerationStatus;
use Illuminate\Contracts\Filesystem\Filesystem;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;
use Tests\Support\InteractsWithMediaTenancy;

uses(InteractsWithMediaTenancy::class);

beforeEach(function (): void {
    config(['filesystems.default' => 'local']);
    Storage::fake('local');
    $this->user = User::factory()->create();
    $this->prepareMediaProject($this->user);
});

describe('Image Upload endpoint', function (): void {
    it('accepts and stores a valid image upload', function (): void {
        $file = UploadedFile::fake()->image('test.png', 100, 100);

        $response = $this->postJson('/api/v1/images/uploads', [
            'file' => $file,
        ]);

        $response
            ->assertStatus(201)
            ->assertJsonStructure([
                'data' => [
                    'id',
                    'mime_type',
                    'size',
                    'original_filename',
                    'expires_at',
                    'created_at',
                ],
            ]);

        $id = $response->json('data.id');
        expect($id)->toBeString()->not->toBeEmpty();

        $record = ImageUploadRecord::query()->find($id);
        expect($record)->not->toBeNull();
        expect($record->mime_type)->toBe('image/png');
        expect($record->disk)->toBe('local');
        expect($record->status)->toBe(ImageUploadRecord::STATUS_READY);
        expect($record->expires_at)->not->toBeNull();

        Storage::disk('local')->assertExists($record->file_path);
    });

    it('returns 422 if no file is provided', function (): void {
        $response = $this->postJson('/api/v1/images/uploads', []);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.file.0', 'The file field is required.');
    });

    it('returns 422 for non-image file', function (): void {
        $file = UploadedFile::fake()->create('document.pdf', 1024, 'application/pdf');

        $response = $this->postJson('/api/v1/images/uploads', [
            'file' => $file,
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('returns 422 for file exceeding max size', function (): void {
        $file = UploadedFile::fake()->image('large.png')->size(10241);

        $response = $this->postJson('/api/v1/images/uploads', [
            'file' => $file,
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('sets expires_at to the two hour staging deadline', function (): void {
        $file = UploadedFile::fake()->image('test.jpg', 100, 100);

        $response = $this->postJson('/api/v1/images/uploads', [
            'file' => $file,
        ]);

        $id = $response->json('data.id');
        $record = ImageUploadRecord::query()->find($id);

        expect($record->expires_at->timestamp)
            ->toBeGreaterThanOrEqual(now()->addHours(2)->subMinute()->timestamp)
            ->toBeLessThanOrEqual(now()->addHours(2)->addMinute()->timestamp);
    });
});

describe('Image Upload storage quota', function (): void {
    it('rejects an upload that exceeds the per-project storage quota', function (): void {
        config(['envai.images.upload_quota_bytes' => 1000]);

        ImageUploadRecord::factory()->count(2)->create([
            'project_id' => (string) $this->mediaProject->getKey(),
            'api_key_id' => (string) $this->mediaApiKey->getKey(),
            'created_by_user_id' => (string) $this->user->getKey(),
            'size' => 600,
        ]);

        $response = $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('quota.png', 100, 100),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.file.0', 'The upload storage quota has been exceeded.');

        expect(ImageUploadRecord::query()->count())->toBe(2);
    });

    it('does not count expired uploads toward the storage quota', function (): void {
        config(['envai.images.upload_quota_bytes' => 1000]);

        ImageUploadRecord::factory()->count(2)->create([
            'project_id' => (string) $this->mediaProject->getKey(),
            'api_key_id' => (string) $this->mediaApiKey->getKey(),
            'created_by_user_id' => (string) $this->user->getKey(),
            'size' => 600,
            'expires_at' => now()->subHour(),
        ]);

        $response = $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('fresh.png', 100, 100),
        ]);

        $response->assertStatus(201);
    });

    it('shares quota across users and keys in the same project', function (): void {
        config(['envai.images.upload_quota_bytes' => 10 * 1024 * 1024]);

        $other = User::factory()->create();
        [$otherKey] = $this->projectKey($this->mediaProject, $other);
        ImageUploadRecord::factory()->count(2)->create([
            'project_id' => (string) $this->mediaProject->getKey(),
            'api_key_id' => (string) $otherKey->getKey(),
            'created_by_user_id' => (string) $other->getKey(),
            'size' => 6 * 1024 * 1024,
        ]);

        $response = $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('mine.png', 100, 100),
        ]);

        $response->assertUnprocessable()
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.file.0', 'The upload storage quota has been exceeded.');
    });

    it('counts uploading reservations toward the quota', function (): void {
        config(['envai.images.upload_quota_bytes' => 1000]);

        ImageUploadRecord::factory()->create([
            'project_id' => (string) $this->mediaProject->getKey(),
            'api_key_id' => (string) $this->mediaApiKey->getKey(),
            'created_by_user_id' => (string) $this->user->getKey(),
            'size' => 900,
            'status' => ImageUploadRecord::STATUS_UPLOADING,
            'expires_at' => now()->addMinutes(30),
        ]);

        $response = $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('reserved.png', 100, 100),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('locks quota aggregation with a postgres advisory transaction lock', function (): void {
        $queries = [];
        DB::listen(function ($query) use (&$queries): void {
            $queries[] = $query->sql;
        });

        $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('advisory.png', 100, 100),
        ])->assertStatus(201);

        expect(collect($queries)->contains(fn (string $sql): bool => str_contains($sql, 'pg_advisory_xact_lock')))->toBeTrue();
    });

    it('counts bound uploads by the parent generation deadline after staging expiry', function (): void {
        config(['envai.images.upload_quota_bytes' => 1500]);

        $request = new ImageGenerationRequestRecord;
        $request->model = 'test/model';
        $request->status = GenerationStatus::Accepted;
        $this->assignMediaGenerationScope($request, $this->user, now()->addHour());
        $request->save();

        $upload = ImageUploadRecord::factory()->create([
            'project_id' => (string) $this->mediaProject->getKey(),
            'api_key_id' => (string) $this->mediaApiKey->getKey(),
            'created_by_user_id' => (string) $this->user->getKey(),
            'request_id' => $request->getKey(),
            'size' => 900,
            'status' => ImageUploadRecord::STATUS_READY,
            'expires_at' => now()->subHour(),
        ]);

        $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('bound.png', 100, 100)->size(1),
        ])->assertStatus(422);

        $expired = new ImageGenerationRequestRecord;
        $expired->model = 'test/model';
        $expired->status = GenerationStatus::Accepted;
        $this->assignMediaGenerationScope($expired, $this->user, now()->subMinute());
        $expired->save();

        $upload->update(['request_id' => $expired->getKey()]);

        $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('bound.png', 100, 100)->size(1),
        ])->assertStatus(201);
    });

    it('counts a freshly created record toward the quota on the next upload', function (): void {
        config(['envai.images.upload_quota_bytes' => 2000]);

        $first = $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('first.png', 100, 100)->size(1),
        ]);

        $first->assertStatus(201);

        $second = $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('second.png', 100, 100)->size(1),
        ]);

        $second
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.file.0', 'The upload storage quota has been exceeded.');

        expect(ImageUploadRecord::query()->count())->toBe(1);
    });
});

describe('Image Upload rate limiting', function (): void {
    it('returns 429 after the upload endpoint rate limit is exhausted', function (): void {
        for ($i = 0; $i < 20; $i++) {
            $response = $this->postJson('/api/v1/images/uploads', [
                'file' => UploadedFile::fake()->image("rate_{$i}.png", 10, 10),
            ]);
        }

        $response->assertStatus(201);

        $limited = $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('rate_limited.png', 10, 10),
        ]);

        $limited
            ->assertStatus(429)
            ->assertJsonPath('error.type', 'too_many_requests');
    });
});

describe('Image Upload single disk', function (): void {
    it('stores the upload on the default filesystem disk and persists its name', function (): void {
        Storage::fake('public');
        config(['filesystems.default' => 'public']);

        $response = $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('configured.png', 50, 50),
        ]);

        $response->assertStatus(201);

        $record = ImageUploadRecord::query()->find($response->json('data.id'));

        expect($record)->not->toBeNull();
        expect($record->disk)->toBe('public');
        expect($record->file_path)->toStartWith('media/v1/local/uploads/');

        Storage::disk('public')->assertExists($record->file_path);
    });

    it('writes the journal before the object and marks it written on success', function (): void {
        $response = $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('journal.png', 50, 50),
        ]);

        $record = ImageUploadRecord::query()->find($response->json('data.id'));

        $journal = MediaStorageObject::query()
            ->where('object_kind', 'staged_upload')
            ->where('scope_id', $record->getKey())
            ->first();

        expect($journal)->not->toBeNull();
        expect($journal->request_id)->toBeNull();
        expect($journal->disk)->toBe('local');
        expect($journal->object_key)->toBe($record->file_path);
        expect($journal->delete_state)->toBe('written');
        expect($journal->written_at)->not->toBeNull();
    });

    it('removes the journal when a failed write is confirmed absent', function (): void {
        $deleted = [];
        $mockDisk = Mockery::mock(Filesystem::class);
        $mockDisk->shouldReceive('put')->once()->andReturn(false);
        $mockDisk->shouldReceive('delete')->once()->andReturnUsing(function (string $path) use (&$deleted): bool {
            $deleted[] = $path;

            return true;
        });

        Storage::shouldReceive('disk')->with('local')->andReturn($mockDisk);

        $response = $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('partial.png', 50, 50),
        ]);

        $response->assertStatus(500);

        expect(ImageUploadRecord::query()->count())->toBe(0);
        expect($deleted)->toHaveCount(1);
        expect(MediaStorageObject::query()->count())->toBe(0);
    });

    it('retains the journal when a failed write cannot be confirmed deleted', function (): void {
        $mockDisk = Mockery::mock(Filesystem::class);
        $mockDisk->shouldReceive('put')->once()->andReturn(false);
        $mockDisk->shouldReceive('delete')->once()->andThrow(new RuntimeException('delete uncertain'));

        Storage::shouldReceive('disk')->with('local')->andReturn($mockDisk);

        $response = $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('uncertain.png', 50, 50),
        ]);

        $response->assertStatus(500);

        expect(ImageUploadRecord::query()->count())->toBe(0);
        expect(MediaStorageObject::query()->count())->toBe(1);
    });

    it('removes the journal when the disk throws and the delete is confirmed', function (): void {
        $deleted = [];
        $mockDisk = Mockery::mock(Filesystem::class);
        $mockDisk->shouldReceive('put')->once()->andThrow(new RuntimeException('disk unavailable'));
        $mockDisk->shouldReceive('delete')->once()->andReturnUsing(function (string $path) use (&$deleted): bool {
            $deleted[] = $path;

            return true;
        });

        Storage::shouldReceive('disk')->with('local')->andReturn($mockDisk);

        $response = $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('throwing.png', 50, 50),
        ]);

        $response->assertStatus(500);

        expect(ImageUploadRecord::query()->count())->toBe(0);
        expect($deleted)->toHaveCount(1);
        expect(MediaStorageObject::query()->count())->toBe(0);
    });

    it('fails closed when the reservation disappears during the object write', function (): void {
        $mockDisk = Mockery::mock(Filesystem::class);
        $mockDisk->shouldReceive('put')->once()->andReturnUsing(function (string $path, string $content): bool {
            ImageUploadRecord::query()->delete();

            return true;
        });
        $mockDisk->shouldReceive('delete')->andReturnTrue();

        Storage::shouldReceive('disk')->with('local')->andReturn($mockDisk);

        $response = $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('purged.png', 50, 50),
        ]);

        $response->assertStatus(500);

        expect(ImageUploadRecord::query()->count())->toBe(0);
        expect(MediaStorageObject::query()->count())->toBe(0);
    });
});
