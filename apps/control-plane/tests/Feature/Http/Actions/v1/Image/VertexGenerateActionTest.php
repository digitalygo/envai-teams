<?php

declare(strict_types=1);

use App\Jobs\AI\SubmitSynchronousImageGeneration;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\User;
use App\Services\AI\Enums\GenerationStatus;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Config;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;
use Tests\Support\InteractsWithMediaTenancy;

uses(InteractsWithMediaTenancy::class);

beforeEach(function (): void {
    Event::fake();
    Storage::fake('public');
    Storage::fake('local');
    Config::set('services.vertex.api_key', 'test-vertex-key');
    $this->user = User::factory()->create();
    $this->prepareMediaProject($this->user);
});

describe('Vertex generate endpoint', function (): void {
    it('accepts a vertex generation request and defers submission to a queue job', function (): void {
        Queue::fake();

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
        expect($record->status)->toBe(GenerationStatus::Accepted);
        expect($record->provider)->toBe('vertex');
        expect($record->completed_at)->toBeNull();
        expect($record->result_payload)->toBeNull();

        Queue::assertPushed(SubmitSynchronousImageGeneration::class, function (SubmitSynchronousImageGeneration $job) use ($record): bool {
            return $job->requestId === (string) $record->getKey()
                && $job->attemptId === $record->current_attempt_id;
        });

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $record->current_attempt_id);
        app()->call([$job, 'handle']);

        $record = $record->fresh();
        expect($record)->not->toBeNull();
        expect($record->status)->toBe(GenerationStatus::Succeeded);
        expect($record->completed_at)->not->toBeNull();
        expect($record->result_payload)->not->toBeNull();
        expect($record->result_payload['model'])->toBe('google/nano-banana-2');
        expect($record->result_payload['prompt'])->toBe('A beautiful sunset');
        expect($record->result_payload['images'])->toHaveCount(1);
        expect($record->result_payload['images'][0]['mime_type'])->toBe('image/png');

        expect($record->result_files)->not->toBeNull();
        expect($record->result_files)->toHaveCount(1);
        expect($record->result_files[0]['disk'])->toBe(config('filesystems.default'));
        expect(str_ends_with($record->result_files[0]['object_key'], '.enc'))->toBeTrue();
        expect($record->result_files[0])->not->toHaveKey('public_url');
        expect($record->result_files[0]['download_url'])->not->toBeNull();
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

    it('accepts vertex request with base64 image input and defers submission to queue', function (): void {
        Queue::fake();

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
                                        'data' => validPngBase64(),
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
        expect($record->status)->toBe(GenerationStatus::Accepted);

        Queue::assertPushed(SubmitSynchronousImageGeneration::class);

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $record->current_attempt_id);
        app()->call([$job, 'handle']);

        $record = $record->fresh();
        expect($record->status)->toBe(GenerationStatus::Succeeded);
    });

    it('accepts vertex request with upload_id image input', function (): void {
        Queue::fake();

        $fakeImageBytes = base64_decode(validPngBase64(), true);
        Storage::disk('local')->put('uploads/vertex-test.png', $fakeImageBytes);

        $upload = ImageUploadRecord::factory()->create([
            'project_id' => (string) $this->mediaProject->getKey(),
            'api_key_id' => (string) $this->mediaApiKey->getKey(),
            'created_by_user_id' => (string) $this->user->getKey(),
            'disk' => 'local',
            'file_path' => 'uploads/vertex-test.png',
            'mime_type' => 'image/png',
            'size' => strlen($fakeImageBytes),
            'original_filename' => 'vertex-test.png',
            'expires_at' => now()->addDay(),
        ]);
        stagedUploadJournal($upload);

        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([
                'candidates' => [
                    [
                        'content' => [
                            'parts' => [
                                [
                                    'inlineData' => [
                                        'mimeType' => 'image/png',
                                        'data' => validPngBase64(),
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
        expect($record->status)->toBe(GenerationStatus::Accepted);
    });

    it('resolves upload_id to base64 bytes when the queued job builds the vertex payload', function (): void {
        Queue::fake();

        $fakeImageBytes = base64_decode(validPngBase64(), true);
        Storage::disk('local')->put('uploads/vertex-job-upload.png', $fakeImageBytes);

        $upload = ImageUploadRecord::factory()->create([
            'project_id' => (string) $this->mediaProject->getKey(),
            'api_key_id' => (string) $this->mediaApiKey->getKey(),
            'created_by_user_id' => (string) $this->user->getKey(),
            'disk' => 'local',
            'file_path' => 'uploads/vertex-job-upload.png',
            'mime_type' => 'image/png',
            'size' => strlen($fakeImageBytes),
            'original_filename' => 'vertex-job-upload.png',
            'expires_at' => now()->addDay(),
        ]);
        stagedUploadJournal($upload);

        $expectedBase64 = base64_encode($fakeImageBytes);

        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([
                'candidates' => [
                    [
                        'content' => [
                            'parts' => [
                                [
                                    'inlineData' => [
                                        'mimeType' => 'image/png',
                                        'data' => validPngBase64(),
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

        $attempt = ImageGenerationAttemptRecord::query()
            ->where('request_id', (string) $record->getKey())
            ->first();

        expect($attempt)->not->toBeNull();

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $attempt->getKey());
        app()->call([$job, 'handle']);

        $record = $record->fresh();
        expect($record->status)->toBe(GenerationStatus::Succeeded);

        Http::assertSent(function (Request $request) use ($expectedBase64): bool {
            $body = json_decode($request->body(), true);
            $parts = $body['contents'][0]['parts'] ?? [];

            $imageParts = array_values(array_filter($parts, fn ($p): bool => isset($p['inlineData'])));

            if ($imageParts === []) {
                return false;
            }

            $imagePart = $imageParts[0];
            $data = $imagePart['inlineData']['data'] ?? null;

            return is_string($data)
                && $data === $expectedBase64
                && ! str_contains($data, 'upl_');
        });

        Http::assertSentCount(1);
    });

    it('returns 202 with accepted status then background job finalizes as failed on Vertex 5xx', function (): void {
        Queue::fake();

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
        expect($record->status)->toBe(GenerationStatus::Accepted);
        expect($record->completed_at)->toBeNull();

        Queue::assertPushed(SubmitSynchronousImageGeneration::class);

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $record->current_attempt_id);
        app()->call([$job, 'handle']);

        $record = $record->fresh();
        expect($record)->not->toBeNull();
        expect($record->status)->toBe(GenerationStatus::Failed);
        expect($record->completed_at)->not->toBeNull();
        expect($record->error_payload)->not->toBeNull();
        expect($record->error_payload['code'])->toBe('provider_5xx');
        expect($record->error_payload['message'])->toBe('Provider server error occurred.');
        expect($record->error_payload['meta']['http_status'])->toBe(500);
    });

    it('returns 202 with accepted status then background job finalizes as failed on Vertex 4xx', function (): void {
        Queue::fake();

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
        expect($record->status)->toBe(GenerationStatus::Accepted);

        Queue::assertPushed(SubmitSynchronousImageGeneration::class);

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $record->current_attempt_id);
        app()->call([$job, 'handle']);

        $record = $record->fresh();
        expect($record->status)->toBe(GenerationStatus::Failed);
        expect($record->error_payload['code'])->toBe('provider_403');
        expect($record->error_payload['message'])->toBe('Provider denied access.');
    });

    it('does not leak raw provider error content in error_payload after background job completes', function (): void {
        Queue::fake();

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

        expect($record->status)->toBe(GenerationStatus::Accepted);

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $record->current_attempt_id);
        app()->call([$job, 'handle']);

        $record = $record->fresh();
        expect($record->error_payload['code'])->toBe('provider_403');
        expect($record->error_payload['message'])->toBe('Provider denied access.');
        expect($record->error_payload['message'])->not->toContain('PERMISSION_DENIED');
        expect($record->error_payload['message'])->not->toContain('User does not have access');
        expect($record->error_payload['meta'])->not->toBeEmpty();
        expect($record->error_payload['meta']['http_status'])->toBe(403);
        expect($record->error_payload['meta']['error_type'] ?? null)->toBe(403);
        expect($record->error_payload['meta'])->not->toHaveKey('error_hash');
        expect($record->error_payload['meta'])->not->toContain('PERMISSION_DENIED');
    });

    it('returns 202 with accepted status then background job finalizes as failed on Vertex transport failure', function (): void {
        Queue::fake();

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
        expect($record->status)->toBe(GenerationStatus::Accepted);
        expect($record->completed_at)->toBeNull();

        Queue::assertPushed(SubmitSynchronousImageGeneration::class);

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $record->current_attempt_id);
        app()->call([$job, 'handle']);

        $record = $record->fresh();
        expect($record)->not->toBeNull();
        expect($record->status)->toBe(GenerationStatus::Failed);
        expect($record->completed_at)->not->toBeNull();
        expect($record->error_payload)->not->toBeNull();
        expect($record->error_payload['code'])->toBe('provider_transport_error');
        expect($record->error_payload['message'])->toBe('Provider transport error occurred.');
        expect($record->error_payload['meta'])->not->toBeEmpty();
        expect($record->error_payload['meta']['error_hash'] ?? null)->not->toBeNull();
        expect($record->error_payload['meta']['error_hash'])->not->toContain('timed out');
        expect($record->error_payload['meta']['error_hash'])->not->toContain('Connection');
    });

    it('returns 202 with accepted status then background job finalizes as failed on 408 Vertex response', function (): void {
        Queue::fake();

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
        expect($record->status)->toBe(GenerationStatus::Accepted);

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $record->current_attempt_id);
        app()->call([$job, 'handle']);

        $record = $record->fresh();
        expect($record->status)->toBe(GenerationStatus::Failed);
        expect($record->error_payload['code'])->toBe('provider_timeout');
        expect($record->error_payload['message'])->toBe('Provider request timed out.');
    });

    it('returns 202 with accepted status then background job finalizes as failed on 429 Vertex response', function (): void {
        Queue::fake();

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
        expect($record->status)->toBe(GenerationStatus::Accepted);

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $record->current_attempt_id);
        app()->call([$job, 'handle']);

        $record = $record->fresh();
        expect($record->status)->toBe(GenerationStatus::Failed);
        expect($record->error_payload['code'])->toBe('provider_429');
        expect($record->error_payload['message'])->toBe('Provider rate limit exceeded.');
    });

    it('handles webp format transparently via background job: sends png upstream, stores webp artifact', function (): void {
        Queue::fake();

        $pngImage = imagecreatetruecolor(1, 1);
        imagefill($pngImage, 0, 0, imagecolorallocate($pngImage, 255, 255, 255));
        ob_start();
        imagepng($pngImage);
        $fakePngBytes = ob_get_clean();
        imagedestroy($pngImage);
        $fakeBase64 = base64_encode($fakePngBytes);

        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([
                'candidates' => [
                    [
                        'content' => [
                            'parts' => [
                                [
                                    'text' => 'Here is your webp image:',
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
            'prompt' => 'A beautiful sunset in webp',
            'webhook_url' => 'https://example.com/webhook',
            'format' => 'webp',
        ]);

        $response->assertSuccessful();

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'google/nano-banana-2')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->status)->toBe(GenerationStatus::Accepted);
        expect($record->request_payload['format'])->toBe('webp');
        expect($record->effective_payload['format'])->toBe('webp');
        expect($record->result_payload)->toBeNull();

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $record->current_attempt_id);
        app()->call([$job, 'handle']);

        $record = $record->fresh();
        expect($record->status)->toBe(GenerationStatus::Succeeded);
        expect($record->result_payload)->not->toBeNull();
        expect($record->result_payload['format'])->toBe('webp');
        expect($record->result_files)->not->toBeNull();
        expect($record->result_files)->toHaveCount(1);
        expect($record->result_files[0]['mime_type'])->toBe('image/webp');
        expect(str_ends_with($record->result_files[0]['object_key'], '.enc'))->toBeTrue();

        Http::assertSent(function (Request $request): bool {
            $body = json_decode($request->body(), true);

            return ($body['generationConfig']['imageConfig']['imageOutputOptions']['mimeType'] ?? null) === 'image/png';
        });
    });
});
