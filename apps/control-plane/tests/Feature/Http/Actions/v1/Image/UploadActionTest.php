<?php

declare(strict_types=1);

use App\Models\ImageUploadRecord;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\Storage;

beforeEach(function (): void {
    Storage::fake('local');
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
