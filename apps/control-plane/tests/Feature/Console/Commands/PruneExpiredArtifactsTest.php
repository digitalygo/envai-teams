<?php

declare(strict_types=1);

use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Services\AI\Enums\GenerationStatus;
use Illuminate\Contracts\Filesystem\Filesystem;
use Illuminate\Support\Facades\Storage;

beforeEach(function (): void {
    Storage::fake('public');
    Storage::fake('local');
});

it('deletes expired local artifact files from disk', function (): void {
    $disk = Storage::disk('public');
    $path = 'generated/01ARZ3NDEK/01ARZ3NDEK_0.png';
    $disk->put($path, 'binary-payload');

    $record = new ImageGenerationRequestRecord;
    $record->model = 'test/model';
    $record->status = GenerationStatus::Succeeded;
    $record->submitted_at = now()->subHours(25);
    $record->completed_at = now()->subHours(25);
    $record->result_files = [
        [
            'disk' => 'public',
            'path' => $path,
            'mime_type' => 'image/png',
            'size' => $disk->size($path),
            'public_url' => $disk->url($path),
        ],
    ];
    $record->expires_at = now()->subHour();
    $record->save();

    expect($disk->exists($path))->toBeTrue();

    $this->artisan('envai:prune-expired-artifacts')
        ->expectsOutputToContain('Pruned 1 artifact files.')
        ->assertExitCode(0);

    expect($disk->exists($path))->toBeFalse();
});

it('clears result_files and nullifies source_url in result_payload after pruning', function (): void {
    $disk = Storage::disk('public');
    $path = 'generated/01ARZ3NDEK/01ARZ3NDEK_0.jpeg';
    $disk->put($path, 'binary-payload');

    $record = new ImageGenerationRequestRecord;
    $record->model = 'test/model';
    $record->status = GenerationStatus::Succeeded;
    $record->submitted_at = now()->subHours(25);
    $record->completed_at = now()->subHours(25);
    $record->result_payload = [
        'model' => 'test/model',
        'provider' => 'replicate',
        'prompt' => 'test',
        'images' => [
            [
                'provider_asset_id' => null,
                'mime_type' => 'image/jpeg',
                'source_url' => '/storage/generated/01ARZ3NDEK/01ARZ3NDEK_0.jpeg',
                'format' => 'jpeg',
            ],
        ],
    ];
    $record->result_files = [
        [
            'disk' => 'public',
            'path' => $path,
            'mime_type' => 'image/jpeg',
            'size' => $disk->size($path),
            'public_url' => $disk->url($path),
        ],
    ];
    $record->expires_at = now()->subHour();
    $record->save();

    $this->artisan('envai:prune-expired-artifacts')->assertExitCode(0);

    $record->refresh();

    expect($record->result_files)->toBeNull();
    expect($record->expires_at)->toBeNull();

    expect($record->result_payload['images'][0]['source_url'])->toBeNull();
});

it('retains result_files metadata and expires_at when physical file deletion fails', function (): void {
    $path = 'generated/01ARZ3NDEK/01ARZ3NDEK_0.png';

    $record = new ImageGenerationRequestRecord;
    $record->model = 'test/model';
    $record->status = GenerationStatus::Succeeded;
    $record->submitted_at = now()->subHours(25);
    $record->completed_at = now()->subHours(25);
    $record->result_files = [
        [
            'disk' => 'public',
            'path' => $path,
            'mime_type' => 'image/png',
            'size' => 1234,
            'public_url' => 'https://example.com/storage/'.$path,
        ],
    ];
    $record->expires_at = now()->subHour();
    $record->save();

    $mockDisk = Mockery::mock(Filesystem::class);
    $mockDisk->shouldReceive('exists')
        ->with($path)
        ->andReturn(true);
    $mockDisk->shouldReceive('delete')
        ->with($path)
        ->andReturn(false);

    Storage::shouldReceive('disk')
        ->with('public')
        ->andReturn($mockDisk);

    $this->artisan('envai:prune-expired-artifacts')
        ->expectsOutputToContain('Retained metadata for 1 failed deletions.')
        ->assertExitCode(0);

    $record->refresh();
    expect($record->result_files)->not->toBeNull();
    expect($record->expires_at)->not->toBeNull();
});

it('deletes expired upload records and their files', function (): void {
    $disk = Storage::disk('local');
    $path = 'uploads/test-upload.png';
    $disk->put($path, 'upload-data');

    $upload = ImageUploadRecord::query()->create([
        'disk' => 'local',
        'file_path' => $path,
        'mime_type' => 'image/png',
        'size' => 11,
        'original_filename' => 'test-upload.png',
        'expires_at' => now()->subHour(),
    ]);

    expect($disk->exists($path))->toBeTrue();

    $this->artisan('envai:prune-expired-artifacts')
        ->expectsOutputToContain('Pruned 1 artifact files.')
        ->assertExitCode(0);

    expect($disk->exists($path))->toBeFalse();
    expect(ImageUploadRecord::query()->find($upload->getKey()))->toBeNull();
});

it('deletes expired upload records even when file is already missing', function (): void {
    $upload = ImageUploadRecord::query()->create([
        'disk' => 'local',
        'file_path' => 'uploads/nonexistent.png',
        'mime_type' => 'image/png',
        'size' => 0,
        'original_filename' => 'nonexistent.png',
        'expires_at' => now()->subHour(),
    ]);

    $this->artisan('envai:prune-expired-artifacts')
        ->assertExitCode(0);

    expect(ImageUploadRecord::query()->find($upload->getKey()))->toBeNull();
});

it('does not delete non-expired upload records', function (): void {
    $disk = Storage::disk('local');
    $path = 'uploads/fresh.png';
    $disk->put($path, 'fresh-data');

    $upload = ImageUploadRecord::query()->create([
        'disk' => 'local',
        'file_path' => $path,
        'mime_type' => 'image/png',
        'size' => 10,
        'original_filename' => 'fresh.png',
        'expires_at' => now()->addHour(),
    ]);

    $this->artisan('envai:prune-expired-artifacts')->assertExitCode(0);

    expect($disk->exists($path))->toBeTrue();
    expect(ImageUploadRecord::query()->find($upload->getKey()))->not->toBeNull();
});

it('deletes expired artifact files from the persisted s3 disk', function (): void {
    Storage::fake('s3');

    $disk = Storage::disk('s3');
    $path = 'generated/s3-record/s3-record_0.png';
    $disk->put($path, 'binary-payload');

    $record = new ImageGenerationRequestRecord;
    $record->model = 'test/model';
    $record->status = GenerationStatus::Succeeded;
    $record->submitted_at = now()->subHours(25);
    $record->completed_at = now()->subHours(25);
    $record->result_files = [
        ['disk' => 's3', 'path' => $path, 'mime_type' => 'image/png', 'size' => $disk->size($path)],
    ];
    $record->expires_at = now()->subHour();
    $record->save();

    $this->artisan('envai:prune-expired-artifacts')
        ->expectsOutputToContain('Pruned 1 artifact files.')
        ->assertExitCode(0);

    expect($disk->exists($path))->toBeFalse();

    $record->refresh();
    expect($record->result_files)->toBeNull();
    expect($record->expires_at)->toBeNull();
});

it('retains metadata when the persisted artifact disk delete throws', function (): void {
    $path = 'generated/throwing-s3/throwing-s3_0.png';

    $record = new ImageGenerationRequestRecord;
    $record->model = 'test/model';
    $record->status = GenerationStatus::Succeeded;
    $record->submitted_at = now()->subHours(25);
    $record->completed_at = now()->subHours(25);
    $record->result_files = [
        ['disk' => 's3', 'path' => $path, 'mime_type' => 'image/png', 'size' => 10],
    ];
    $record->expires_at = now()->subHour();
    $record->save();

    $mockDisk = Mockery::mock(Filesystem::class);
    $mockDisk->shouldReceive('exists')->with($path)->andReturn(true);
    $mockDisk->shouldReceive('delete')->with($path)->andThrow(new RuntimeException('s3 delete failed'));

    Storage::shouldReceive('disk')->with('s3')->andReturn($mockDisk);

    $this->artisan('envai:prune-expired-artifacts')
        ->expectsOutputToContain('Retained metadata for 1 failed deletions.')
        ->assertExitCode(0);

    $record->refresh();
    expect($record->result_files)->not->toBeNull();
    expect($record->expires_at)->not->toBeNull();
});

it('retains metadata when the persisted artifact disk cannot be resolved', function (): void {
    $path = 'generated/broken-disk/broken-disk_0.png';

    $record = new ImageGenerationRequestRecord;
    $record->model = 'test/model';
    $record->status = GenerationStatus::Succeeded;
    $record->submitted_at = now()->subHours(25);
    $record->completed_at = now()->subHours(25);
    $record->result_files = [
        ['disk' => 'broken-disk', 'path' => $path, 'mime_type' => 'image/png', 'size' => 10],
    ];
    $record->expires_at = now()->subHour();
    $record->save();

    Storage::shouldReceive('disk')->with('broken-disk')->andThrow(new RuntimeException('disk not configured'));

    $this->artisan('envai:prune-expired-artifacts')
        ->expectsOutputToContain('Retained metadata for 1 failed deletions.')
        ->assertExitCode(0);

    $record->refresh();
    expect($record->result_files)->not->toBeNull();
    expect($record->expires_at)->not->toBeNull();
});

it('preserves remote artifacts as non-deletable metadata', function (): void {
    $record = new ImageGenerationRequestRecord;
    $record->model = 'test/model';
    $record->status = GenerationStatus::Succeeded;
    $record->submitted_at = now()->subHours(25);
    $record->completed_at = now()->subHours(25);
    $record->result_files = [
        ['disk' => 'remote', 'path' => 'remote/path.png', 'mime_type' => 'image/png', 'size' => 10],
    ];
    $record->expires_at = now()->subHour();
    $record->save();

    $this->artisan('envai:prune-expired-artifacts')
        ->expectsOutputToContain('Pruned 0 artifact files.')
        ->assertExitCode(0);

    $record->refresh();
    expect($record->result_files)->not->toBeNull();
    expect($record->result_files[0]['disk'])->toBe('remote');
    expect($record->expires_at)->not->toBeNull();
});

it('retains uploads when the upload disk delete throws', function (): void {
    $upload = ImageUploadRecord::query()->create([
        'disk' => 's3',
        'file_path' => 'uploads/throwing.png',
        'mime_type' => 'image/png',
        'size' => 11,
        'original_filename' => 'throwing.png',
        'expires_at' => now()->subHour(),
    ]);

    $mockDisk = Mockery::mock(Filesystem::class);
    $mockDisk->shouldReceive('exists')->with('uploads/throwing.png')->andReturn(true);
    $mockDisk->shouldReceive('delete')->with('uploads/throwing.png')->andThrow(new RuntimeException('s3 delete failed'));

    Storage::shouldReceive('disk')->with('s3')->andReturn($mockDisk);

    $this->artisan('envai:prune-expired-artifacts')
        ->expectsOutputToContain('Retained metadata for 1 failed deletions.')
        ->assertExitCode(0);

    expect(ImageUploadRecord::query()->find($upload->getKey()))->not->toBeNull();
});

it('retains uploads when the upload disk cannot be resolved', function (): void {
    $upload = ImageUploadRecord::query()->create([
        'disk' => 'broken-disk',
        'file_path' => 'uploads/broken.png',
        'mime_type' => 'image/png',
        'size' => 11,
        'original_filename' => 'broken.png',
        'expires_at' => now()->subHour(),
    ]);

    Storage::shouldReceive('disk')->with('broken-disk')->andThrow(new RuntimeException('disk not configured'));

    $this->artisan('envai:prune-expired-artifacts')
        ->expectsOutputToContain('Retained metadata for 1 failed deletions.')
        ->assertExitCode(0);

    expect(ImageUploadRecord::query()->find($upload->getKey()))->not->toBeNull();
});
