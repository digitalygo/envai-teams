<?php

declare(strict_types=1);

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\GenerationStatus;
use Illuminate\Contracts\Filesystem\Filesystem;
use Illuminate\Support\Facades\Storage;

beforeEach(function (): void {
    Storage::fake('public');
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
        ->expectsOutputToContain('Pruned 1 artifact files across 1 records.')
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
