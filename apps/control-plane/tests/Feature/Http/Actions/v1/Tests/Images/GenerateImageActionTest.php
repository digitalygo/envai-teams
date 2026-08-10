<?php

declare(strict_types=1);

use App\Actions\v1\Tests\Images\GenerateImageAction;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Collection;

describe('Generate Image Endpoint', function (): void {
    it('returns success with valid multipart upload containing multiple images', function (): void {
        $files = [
            UploadedFile::fake()->image('photo1.jpg', 800, 600),
            UploadedFile::fake()->image('photo2.png', 1024, 768),
        ];

        $response = $this->postJson('/api/v1/tests/images/generate', [
            'files' => $files,
            'prompt' => 'A beautiful sunset over the mountains',
            'model_code' => 'google/nano-banana-2',
        ]);

        $response
            ->assertSuccessful()
            ->assertJsonStructure([
                'data' => [
                    'status',
                    'prompt',
                    'model_code',
                    'files_count',
                    'files',
                    'received_at',
                ],
            ])
            ->assertJsonPath('data.status', 'received')
            ->assertJsonPath('data.prompt', 'A beautiful sunset over the mountains')
            ->assertJsonPath('data.model_code', 'google/nano-banana-2')
            ->assertJsonPath('data.files_count', 2)
            ->assertJsonPath('data.files.0.original_name', 'photo1.jpg')
            ->assertJsonPath('data.files.1.original_name', 'photo2.png');
    });

    it('returns success with a single file', function (): void {
        $file = UploadedFile::fake()->image('single.jpg', 400, 300);

        $response = $this->postJson('/api/v1/tests/images/generate', [
            'files' => [$file],
            'prompt' => 'A cat wearing a hat',
            'model_code' => 'google/nano-banana-2',
        ]);

        $response
            ->assertSuccessful()
            ->assertJsonPath('data.status', 'received')
            ->assertJsonPath('data.files_count', 1);
    });
});

describe('Generate Image Action handle method', function (): void {
    it('returns structured summary from handle method', function (): void {
        $file1 = UploadedFile::fake()->image('test1.jpg', 100, 100);
        $file2 = UploadedFile::fake()->image('test2.png', 200, 200);

        $data = new Collection([
            'files' => [$file1, $file2],
            'prompt' => 'Test prompt',
            'model_code' => 'google/nano-banana-2',
        ]);

        $action = new GenerateImageAction;
        $result = $action->handle($data);

        expect($result)
            ->toBeArray()
            ->toHaveKey('status')
            ->toHaveKey('prompt')
            ->toHaveKey('model_code')
            ->toHaveKey('files_count')
            ->toHaveKey('files')
            ->toHaveKey('received_at');

        expect($result['status'])->toBe('received');
        expect($result['files_count'])->toBe(2);
        expect($result['files'])->toBeArray()->toHaveCount(2);
        expect($result['files'][0])->toHaveKeys(['original_name', 'mime_type', 'size']);
        expect($result['files'][1])->toHaveKeys(['original_name', 'mime_type', 'size']);
        expect($result['received_at'])->toBeString();
    });
});

describe('Generate Image Validation Errors', function (): void {
    it('returns 422 when files array is missing', function (): void {
        $response = $this->postJson('/api/v1/tests/images/generate', [
            'prompt' => 'A prompt',
            'model_code' => 'google/nano-banana-2',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonStructure([
                'error' => [
                    'type',
                    'message',
                    'details',
                ],
            ])
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.files.0', 'The files field is required.');
    });

    it('returns 422 when files array is empty', function (): void {
        $response = $this->postJson('/api/v1/tests/images/generate', [
            'files' => [],
            'prompt' => 'A prompt',
            'model_code' => 'google/nano-banana-2',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.files.0', 'The files field is required.');
    });

    it('returns 422 when prompt is missing', function (): void {
        $file = UploadedFile::fake()->image('test.jpg', 100, 100);

        $response = $this->postJson('/api/v1/tests/images/generate', [
            'files' => [$file],
            'model_code' => 'google/nano-banana-2',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.prompt.0', 'The prompt field is required.');
    });

    it('returns 422 when prompt exceeds max length', function (): void {
        $file = UploadedFile::fake()->image('test.jpg', 100, 100);

        $response = $this->postJson('/api/v1/tests/images/generate', [
            'files' => [$file],
            'prompt' => str_repeat('a', 5001),
            'model_code' => 'google/nano-banana-2',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.prompt.0', 'The prompt field must not be greater than 5000 characters.');
    });

    it('returns 422 when model_code is missing', function (): void {
        $file = UploadedFile::fake()->image('test.jpg', 100, 100);

        $response = $this->postJson('/api/v1/tests/images/generate', [
            'files' => [$file],
            'prompt' => 'A prompt',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.model_code.0', 'The model code field is required.');
    });

    it('returns 422 when model_code exceeds max length', function (): void {
        $file = UploadedFile::fake()->image('test.jpg', 100, 100);

        $response = $this->postJson('/api/v1/tests/images/generate', [
            'files' => [$file],
            'prompt' => 'A prompt',
            'model_code' => str_repeat('a', 256),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.model_code.0', 'The model code field must not be greater than 255 characters.');
    });

    it('returns 422 when file exceeds max size', function (): void {
        $file = UploadedFile::fake()->image('big.jpg', 1, 1)->size(10241);

        $response = $this->postJson('/api/v1/tests/images/generate', [
            'files' => [$file],
            'prompt' => 'A prompt',
            'model_code' => 'google/nano-banana-2',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('returns 422 when files count exceeds limit of 4', function (): void {
        $files = [
            UploadedFile::fake()->image('img1.jpg', 100, 100),
            UploadedFile::fake()->image('img2.jpg', 100, 100),
            UploadedFile::fake()->image('img3.jpg', 100, 100),
            UploadedFile::fake()->image('img4.jpg', 100, 100),
            UploadedFile::fake()->image('img5.jpg', 100, 100),
        ];

        $response = $this->postJson('/api/v1/tests/images/generate', [
            'files' => $files,
            'prompt' => 'A prompt',
            'model_code' => 'google/nano-banana-2',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.files.0', 'The files field must not have more than 4 items.');
    });

    it('returns 403 when accessed in production environment', function (): void {
        app()['env'] = 'production';

        $file = UploadedFile::fake()->image('test.jpg', 100, 100);

        $response = $this->postJson('/api/v1/tests/images/generate', [
            'files' => [$file],
            'prompt' => 'A prompt',
            'model_code' => 'google/nano-banana-2',
        ]);

        $response
            ->assertStatus(403)
            ->assertJsonPath('error.type', 'access_denied');
    });
});
