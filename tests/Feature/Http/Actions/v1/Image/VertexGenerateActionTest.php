<?php

declare(strict_types=1);

use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Services\AI\Enums\GenerationStatus;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Support\Facades\Config;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Storage;

beforeEach(function (): void {
    Event::fake();
    Storage::fake('public');
    Storage::fake('local');
    Config::set('services.vertex.api_key', 'test-vertex-key');
});

describe('Vertex generate endpoint', function (): void {
    it('accepts and finalizes a synchronous Vertex generation request', function (): void {
        $pngImage = imagecreatetruecolor(1, 1);
        imagefill($pngImage, 0, 0, imagecolorallocate($pngImage, 255, 255, 255));
        ob_start();
        imagepng($pngImage);
        $fakeImageBytes = ob_get_clean();
        imagedestroy($pngImage);
        $fakeBase64 = base64_encode($fakeImageBytes);

        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([
                'candidates' => [
                    [
                        'content' => [
                            'parts' => [
                                [
                                    'text' => 'Here is your generated image:',
                                ],
                                [
                                    'inlineData' => [
                                        'mimeType' => 'image/png',
                                        'data' => $fakeBase64,
                                    ],
                                ],
                            ],
                        ],
                    ],
                ],
            ], 200),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'providers' => ['vertex'],
            'prompt' => 'A beautiful sunset',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response
            ->assertStatus(202)
            ->assertJsonStructure([
                'data' => [
                    'id',
                    'status',
                    'provider',
                    'model',
                    'webhook_url',
                    'status_url',
                    'created_at',
                ],
            ])
            ->assertJsonPath('data.model', 'google/nano-banana-2')
            ->assertJsonPath('data.provider', 'vertex');

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'google/nano-banana-2')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->status)->toBe(GenerationStatus::Succeeded);
        expect($record->provider)->toBe('vertex');
        expect($record->completed_at)->not->toBeNull();
        expect($record->result_payload)->not->toBeNull();
        expect($record->result_payload['model'])->toBe('google/nano-banana-2');
        expect($record->result_payload['prompt'])->toBe('A beautiful sunset');
        expect($record->result_payload['images'])->toHaveCount(1);
        expect($record->result_payload['images'][0]['mime_type'])->toBe('image/png');

        $record = $record->fresh();
        expect($record->result_files)->not->toBeNull();
        expect($record->result_files)->toHaveCount(1);
        expect($record->result_files[0]['disk'])->toBe('public');
        expect(str_ends_with($record->result_files[0]['path'], '.png'))->toBeTrue();
        expect($record->result_files[0]['public_url'])->not->toBeNull();
    });

    it('returns 422 for unsupported model_settings on vertex models', function (): void {
        Http::fake();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'providers' => ['vertex'],
            'prompt' => 'A test',
            'webhook_url' => 'https://example.com/webhook',
            'model_settings' => [
                'seed' => 42,
            ],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('returns 422 with url input image type on vertex endpoint', function (): void {
        Http::fake();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'providers' => ['vertex'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                ['type' => 'url', 'payload' => 'https://example.com/img.jpg'],
            ],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('accepts vertex request with base64 image input', function (): void {
        $img = imagecreatetruecolor(1, 1);
        imagefill($img, 0, 0, imagecolorallocate($img, 0, 0, 0));
        ob_start();
        imagepng($img);
        $pngBinary = ob_get_clean();
        imagedestroy($img);
        $base64 = base64_encode($pngBinary);

        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([
                'candidates' => [
                    [
                        'content' => [
                            'parts' => [
                                [
                                    'inlineData' => [
                                        'mimeType' => 'image/png',
                                        'data' => 'ZmFrZS1pbWFnZS1kYXRh',
                                    ],
                                ],
                            ],
                        ],
                    ],
                ],
            ], 200),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'providers' => ['vertex'],
            'prompt' => 'Edit this image',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                [
                    'type' => 'base64',
                    'payload' => $base64,
                    'mime_type' => 'image/png',
                ],
            ],
        ]);

        $response->assertStatus(202);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'google/nano-banana-2')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->provider)->toBe('vertex');
        expect($record->status)->toBe(GenerationStatus::Succeeded);
    });

    it('accepts vertex request with upload_id image input', function (): void {
        $fakeImage = 'fake-upload-content';
        Storage::disk('local')->put('uploads/vertex-test.png', $fakeImage);

        $upload = ImageUploadRecord::query()->create([
            'disk' => 'local',
            'file_path' => 'uploads/vertex-test.png',
            'mime_type' => 'image/png',
            'size' => strlen($fakeImage),
            'original_filename' => 'vertex-test.png',
            'expires_at' => now()->addDay(),
        ]);

        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([
                'candidates' => [
                    [
                        'content' => [
                            'parts' => [
                                [
                                    'inlineData' => [
                                        'mimeType' => 'image/png',
                                        'data' => 'ZmFrZS1pbWFnZS1kYXRh',
                                    ],
                                ],
                            ],
                        ],
                    ],
                ],
            ], 200),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'providers' => ['vertex'],
            'prompt' => 'Edit this image',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                [
                    'type' => 'upload_id',
                    'payload' => (string) $upload->getKey(),
                ],
            ],
        ]);

        $response->assertStatus(202);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'google/nano-banana-2')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->provider)->toBe('vertex');
    });

    it('returns 202 and finalizes record as failed on Vertex 5xx response', function (): void {
        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([
                'error' => ['code' => 500, 'message' => 'Internal Server Error', 'status' => 'INTERNAL'],
            ], 500),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'providers' => ['vertex'],
            'prompt' => 'A test prompt',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response->assertStatus(202);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'google/nano-banana-2')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->status)->toBe(GenerationStatus::Failed);
        expect($record->completed_at)->not->toBeNull();
        expect($record->error_payload)->not->toBeNull();
        expect($record->error_payload['code'])->toBe('provider_5xx');
        expect($record->error_payload['message'])->toBe('Provider server error occurred.');
    });

    it('returns 202 and finalizes record as failed on Vertex 4xx response', function (): void {
        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([
                'error' => ['code' => 403, 'message' => 'PERMISSION_DENIED: User does not have access', 'status' => 'PERMISSION_DENIED'],
            ], 403),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'providers' => ['vertex'],
            'prompt' => 'A test prompt',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response->assertStatus(202);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'google/nano-banana-2')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->status)->toBe(GenerationStatus::Failed);
        expect($record->error_payload['code'])->toBe('provider_4xx');
        expect($record->error_payload['message'])->toBe('Provider client error occurred.');
    });

    it('does not leak raw provider error content in error_payload', function (): void {
        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([
                'error' => [
                    'code' => 403,
                    'message' => 'PERMISSION_DENIED: User does not have access to this model',
                    'status' => 'PERMISSION_DENIED',
                ],
            ], 403),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'providers' => ['vertex'],
            'prompt' => 'A test prompt',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response->assertStatus(202);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'google/nano-banana-2')
            ->first();

        expect($record->error_payload['code'])->toBe('provider_4xx');
        expect($record->error_payload['message'])->toBe('Provider client error occurred.');
        expect($record->error_payload['message'])->not->toContain('PERMISSION_DENIED');
        expect($record->error_payload['message'])->not->toContain('User does not have access');
        expect($record->error_payload['meta'])->toBe([]);
    });

    it('returns 202 and finalizes record as failed on Vertex transport failure', function (): void {
        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => function (): never {
                throw new ConnectionException('Connection timed out');
            },
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'providers' => ['vertex'],
            'prompt' => 'A test prompt',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response->assertStatus(202);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'google/nano-banana-2')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->status)->toBe(GenerationStatus::Failed);
        expect($record->completed_at)->not->toBeNull();
        expect($record->error_payload)->not->toBeNull();
        expect($record->error_payload['code'])->toBe('provider_transport_error');
        expect($record->error_payload['message'])->toBe('Provider transport error occurred.');
    });

    it('returns 202 and finalizes record as failed on 408 Vertex response', function (): void {
        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([], 408),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'providers' => ['vertex'],
            'prompt' => 'A test prompt',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response->assertStatus(202);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'google/nano-banana-2')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->status)->toBe(GenerationStatus::Failed);
        expect($record->error_payload['code'])->toBe('provider_timeout');
        expect($record->error_payload['message'])->toBe('Provider request timed out.');
    });

    it('returns 202 and finalizes record as failed on 429 Vertex response', function (): void {
        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([], 429),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'providers' => ['vertex'],
            'prompt' => 'A test prompt',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response->assertStatus(202);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'google/nano-banana-2')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->status)->toBe(GenerationStatus::Failed);
        expect($record->error_payload['code'])->toBe('provider_429');
        expect($record->error_payload['message'])->toBe('Provider rate limit exceeded.');
    });
});
