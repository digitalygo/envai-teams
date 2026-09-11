<?php

declare(strict_types=1);

use App\Models\ImageUploadRecord;
use App\Models\User;
use Illuminate\Contracts\Cache\Lock;
use Illuminate\Contracts\Cache\LockTimeoutException;
use Illuminate\Contracts\Filesystem\Filesystem;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\Storage;

beforeEach(function (): void {
    Storage::fake('local');
    $this->user = User::factory()->create();
    $this->actingAs($this->user);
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

    it('sets expires_at to 24 hours from now', function (): void {
        $file = UploadedFile::fake()->image('test.jpg', 100, 100);

        $response = $this->postJson('/api/v1/images/uploads', [
            'file' => $file,
        ]);

        $id = $response->json('data.id');
        $record = ImageUploadRecord::query()->find($id);

        expect($record->expires_at->timestamp)
            ->toBeGreaterThanOrEqual(now()->addDay()->subMinute()->timestamp)
            ->toBeLessThanOrEqual(now()->addDay()->addMinute()->timestamp);
    });
});

describe('Image Upload storage quota', function (): void {
    it('rejects an upload that exceeds the per-user storage quota', function (): void {
        config(['envai.images.upload_quota_bytes' => 1000]);

        ImageUploadRecord::factory()->count(2)->create([
            'user_id' => $this->user->getKey(),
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
            'user_id' => $this->user->getKey(),
            'size' => 600,
            'expires_at' => now()->subHour(),
        ]);

        $response = $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('fresh.png', 100, 100),
        ]);

        $response->assertStatus(201);
    });

    it('does not count other users uploads toward the quota', function (): void {
        config(['envai.images.upload_quota_bytes' => 10 * 1024 * 1024]);

        $other = User::factory()->create();
        ImageUploadRecord::factory()->count(2)->create([
            'user_id' => $other->getKey(),
            'size' => 6 * 1024 * 1024,
        ]);

        $response = $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('mine.png', 100, 100),
        ]);

        $response->assertStatus(201);
    });

    it('returns 422 when the quota lock cannot be acquired', function (): void {
        $store = app('cache.store');

        $lock = Mockery::mock(Lock::class);
        $lock->shouldReceive('block')->andThrow(LockTimeoutException::class);
        $lock->shouldReceive('release')->andReturnNull();

        Cache::shouldReceive('lock')->once()->andReturn($lock);
        Cache::shouldReceive('driver')->andReturn($store);

        $response = $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('locked.png', 100, 100),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.file.0', 'Upload temporarily unavailable, retry.');
    });

    it('acquires the quota lock with the configured lease seconds', function (): void {
        config(['envai.images.upload_quota_lock_seconds' => 120]);

        $store = app('cache.store');
        $captured = [];

        $lock = Mockery::mock(Lock::class);
        $lock->shouldReceive('block')->once()->with(5)->andReturnTrue();
        $lock->shouldReceive('release')->once()->andReturnNull();

        Cache::shouldReceive('lock')->once()->withArgs(function (string $name, int $seconds) use (&$captured): bool {
            $captured = [$name, $seconds];

            return true;
        })->andReturn($lock);
        Cache::shouldReceive('driver')->andReturn($store);

        $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('lease.png', 100, 100),
        ])->assertStatus(201);

        expect($captured[1])->toBe(120);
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

describe('Image Upload configured disk', function (): void {
    it('stores the upload on the configured disk and persists its name', function (): void {
        Storage::fake('public');
        config(['envai.images.upload_disk' => 'public']);

        $response = $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('configured.png', 50, 50),
        ]);

        $response->assertStatus(201);

        $record = ImageUploadRecord::query()->find($response->json('data.id'));

        expect($record)->not->toBeNull();
        expect($record->disk)->toBe('public');
        expect($record->file_path)->toStartWith('uploads/');

        Storage::disk('public')->assertExists($record->file_path);
    });

    it('stores s3 uploads with explicit private visibility', function (): void {
        config(['envai.images.upload_disk' => 's3']);

        $mockDisk = Mockery::mock(Filesystem::class);
        $mockDisk->shouldReceive('putFileAs')
            ->once()
            ->with('uploads', Mockery::type(UploadedFile::class), Mockery::type('string'), ['visibility' => 'private'])
            ->andReturn('uploads/s3-private.png');

        Storage::shouldReceive('disk')->with('s3')->andReturn($mockDisk);

        $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('s3-private.png', 50, 50),
        ])->assertStatus(201);

        $record = ImageUploadRecord::query()->latest('created_at')->first();

        expect($record)->not->toBeNull();
        expect($record->disk)->toBe('s3');
    });

    it('deletes the partial upload and fails when the configured disk returns false', function (): void {
        config(['envai.images.upload_disk' => 'public']);

        $deleted = [];
        $mockDisk = Mockery::mock(Filesystem::class);
        $mockDisk->shouldReceive('putFileAs')->once()->andReturn(false);
        $mockDisk->shouldReceive('delete')->once()->andReturnUsing(function (string $path) use (&$deleted): bool {
            $deleted[] = $path;

            return true;
        });

        Storage::shouldReceive('disk')->with('public')->andReturn($mockDisk);

        $response = $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('partial.png', 50, 50),
        ]);

        $response->assertStatus(500);

        expect(ImageUploadRecord::query()->count())->toBe(0);
        expect($deleted)->toHaveCount(1);
        expect($deleted[0])->toStartWith('uploads/');
    });

    it('deletes the partial upload and fails when the configured disk throws', function (): void {
        config(['envai.images.upload_disk' => 'public']);

        $deleted = [];
        $mockDisk = Mockery::mock(Filesystem::class);
        $mockDisk->shouldReceive('putFileAs')->once()->andThrow(new RuntimeException('disk unavailable'));
        $mockDisk->shouldReceive('delete')->once()->andReturnUsing(function (string $path) use (&$deleted): bool {
            $deleted[] = $path;

            return true;
        });

        Storage::shouldReceive('disk')->with('public')->andReturn($mockDisk);

        $response = $this->postJson('/api/v1/images/uploads', [
            'file' => UploadedFile::fake()->image('throwing.png', 50, 50),
        ]);

        $response->assertStatus(500);

        expect(ImageUploadRecord::query()->count())->toBe(0);
        expect($deleted)->toHaveCount(1);
    });
});
