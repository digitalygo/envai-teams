<?php

declare(strict_types=1);

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\GenerationStatus;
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
        $fakeImageBytes = 'fake-image-data-bytes';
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
            'model' => 'vertex/nano-banana-2',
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
            ->assertJsonPath('data.model', 'vertex/nano-banana-2')
            ->assertJsonPath('data.provider', 'vertex');

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'vertex/nano-banana-2')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->status)->toBe(GenerationStatus::Succeeded);
        expect($record->provider)->toBe('vertex');
        expect($record->completed_at)->not->toBeNull();
        expect($record->result_payload)->not->toBeNull();
        expect($record->result_payload['model'])->toBe('vertex/nano-banana-2');
        expect($record->result_payload['prompt'])->toBe('A beautiful sunset');
        expect($record->result_payload['images'])->toHaveCount(1);
        expect($record->result_payload['images'][0]['mime_type'])->toBe('image/png');
        expect($record->result_files)->toHaveCount(1);
        expect($record->result_files[0]['mime_type'])->toBe('image/png');
        expect($record->result_files[0]['size'])->toBe(strlen($fakeImageBytes));

        Storage::disk('public')->assertExists($record->result_files[0]['path']);
    });

    it('finalizes result with persisted binary in storage', function (): void {
        $fakeImageBytes = str_repeat('x', 100);
        $fakeBase64 = base64_encode($fakeImageBytes);

        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([
                'candidates' => [
                    [
                        'content' => [
                            'parts' => [
                                ['text' => 'Done.'],
                                [
                                    'inlineData' => [
                                        'mimeType' => 'image/jpeg',
                                        'data' => $fakeBase64,
                                    ],
                                ],
                            ],
                        ],
                    ],
                ],
            ], 200),
        ]);

        $this->postJson('/api/v1/images/generations', [
            'model' => 'vertex/nano-banana-pro',
            'prompt' => 'Test image',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'vertex/nano-banana-pro')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->result_files)->toHaveCount(1);

        $storedPath = $record->result_files[0]['path'];
        Storage::disk('public')->assertExists($storedPath);

        $content = Storage::disk('public')->get($storedPath);
        expect($content)->toBe($fakeImageBytes);
    });

    it('accepts request with aspect_ratio, resolution, and format for Vertex model', function (): void {
        $fakeBase64 = base64_encode('img');

        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([
                'candidates' => [
                    [
                        'content' => [
                            'parts' => [
                                ['text' => 'OK.'],
                                [
                                    'inlineData' => [
                                        'mimeType' => 'image/webp',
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
            'model' => 'vertex/nano-banana-2',
            'prompt' => 'A cyberpunk city',
            'webhook_url' => 'https://example.com/webhook',
            'aspect_ratio' => '16:9',
            'resolution' => '4k',
            'format' => 'webp',
        ]);

        $response->assertStatus(202);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'vertex/nano-banana-2')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->effective_payload['aspect_ratio'])->toBe('16:9');
        expect($record->effective_payload['resolution'])->toBe('4k');
        expect($record->effective_payload['format'])->toBe('webp');
    });

    it('rejects Vertex model with url type input_images at action level', function (): void {
        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'vertex/nano-banana-2',
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                [
                    'type' => 'url',
                    'payload' => 'https://example.com/image.png',
                ],
            ],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('rejects Vertex model with model_settings', function (): void {
        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'vertex/nano-banana-2',
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'model_settings' => ['safety_tolerance' => 2],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        expect(ImageGenerationRequestRecord::query()->count())->toBe(0);
    });

    it('handles multiple generated images from Vertex response', function (): void {
        $img1 = base64_encode('image1');
        $img2 = base64_encode('image2');

        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([
                'candidates' => [
                    [
                        'content' => [
                            'parts' => [
                                ['text' => 'Two images.'],
                                [
                                    'inlineData' => [
                                        'mimeType' => 'image/png',
                                        'data' => $img1,
                                    ],
                                ],
                                [
                                    'inlineData' => [
                                        'mimeType' => 'image/png',
                                        'data' => $img2,
                                    ],
                                ],
                            ],
                        ],
                    ],
                ],
            ], 200),
        ]);

        $this->postJson('/api/v1/images/generations', [
            'model' => 'vertex/nano-banana-2',
            'prompt' => 'Two images please',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'vertex/nano-banana-2')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->result_payload['images'])->toHaveCount(2);
        expect($record->result_files)->toHaveCount(2);

        Storage::disk('public')->assertExists($record->result_files[0]['path']);
        Storage::disk('public')->assertExists($record->result_files[1]['path']);
    });

    it('fails with terminal failed status on malformed 2xx Vertex response', function (): void {
        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response('not-json', 200),
        ]);

        $this->postJson('/api/v1/images/generations', [
            'model' => 'vertex/nano-banana-2',
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'vertex/nano-banana-2')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->status)->toBe(GenerationStatus::Failed);
        expect($record->completed_at)->not->toBeNull();
    });

    it('fails with terminal failed status on empty-object 2xx Vertex response', function (): void {
        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([], 200),
        ]);

        $this->postJson('/api/v1/images/generations', [
            'model' => 'vertex/nano-banana-2',
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'vertex/nano-banana-2')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->status)->toBe(GenerationStatus::Failed);
        expect($record->completed_at)->not->toBeNull();
    });

    it('rejects Vertex webhook route', function (): void {
        $response = $this->postJson('/api/v1/webhooks/providers/vertex');

        $response->assertStatus(405);
    });
});
