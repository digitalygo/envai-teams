<?php

declare(strict_types=1);

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\GenerationStatus;
use Illuminate\Support\Facades\Http;

beforeEach(function (): void {
    Http::fake();
    config()->set('services.fal.api_key', 'test-fal-key');
});

describe('Fal Image Generate endpoint', function (): void {
    it('accepts a valid generation request for fal/nano-banana-2', function (): void {
        Http::fake([
            'queue.fal.run/*' => Http::response([
                'request_id' => 'req-fal-integration',
                'response_url' => 'https://queue.fal.run/fal-ai/nano-banana-2/requests/req-fal-integration',
                'status_url' => 'https://queue.fal.run/fal-ai/nano-banana-2/requests/req-fal-integration/status',
            ], 200),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'fal/nano-banana-2',
            'prompt' => 'A beautiful sunset over the mountains',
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
            ->assertJsonPath('data.model', 'fal/nano-banana-2')
            ->assertJsonPath('data.provider', 'fal');

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'fal/nano-banana-2')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->status)->toBeInstanceOf(GenerationStatus::class);
        expect($record->provider)->toBe('fal');
    });

    it('accepts a request for fal/nano-banana-pro with resolution and aspect_ratio', function (): void {
        Http::fake([
            'queue.fal.run/*' => Http::response([
                'request_id' => 'req-fal-pro',
                'status_url' => 'https://queue.fal.run/fal-ai/nano-banana-pro/requests/req-fal-pro/status',
            ], 200),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'fal/nano-banana-pro',
            'prompt' => 'A professional product photo',
            'webhook_url' => 'https://example.com/webhook',
            'resolution' => '2k',
            'aspect_ratio' => '16:9',
            'format' => 'png',
            'model_settings' => [
                'enable_web_search' => true,
            ],
        ]);

        $response->assertStatus(202);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'fal/nano-banana-pro')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->provider)->toBe('fal');
        expect($record->effective_payload['resolution'])->toBe('2k');
    });

    it('accepts a request for fal/flux-2-pro with dimensions', function (): void {
        Http::fake([
            'queue.fal.run/*' => Http::response([
                'request_id' => 'req-fal-flux',
                'status_url' => 'https://queue.fal.run/fal-ai/flux-2-pro/requests/req-fal-flux/status',
            ], 200),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'fal/flux-2-pro',
            'prompt' => 'A cyberpunk city at night',
            'webhook_url' => 'https://example.com/webhook',
            'dimensions' => ['width' => 1024, 'height' => 768],
            'format' => 'webp',
            'model_settings' => [
                'seed' => 42,
            ],
        ]);

        $response->assertStatus(202);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'fal/flux-2-pro')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->provider)->toBe('fal');
    });

    it('accepts a request for fal/flux-schnell', function (): void {
        Http::fake([
            'queue.fal.run/*' => Http::response([
                'request_id' => 'req-fal-schnell',
                'status_url' => 'https://queue.fal.run/fal-ai/flux/schnell/requests/req-fal-schnell/status',
            ], 200),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'fal/flux-schnell',
            'prompt' => 'A quick sketch of a cat',
            'webhook_url' => 'https://example.com/webhook',
            'dimensions' => ['width' => 512, 'height' => 512],
        ]);

        $response->assertStatus(202);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'fal/flux-schnell')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->provider)->toBe('fal');
    });

    it('returns 422 with unsupported resolution for flux models', function (): void {
        Http::fake();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'fal/flux-2-pro',
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'resolution' => '2k',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('returns 422 with input_images on base banana endpoint', function (): void {
        Http::fake();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'fal/nano-banana-2',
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

    it('returns 422 with input_images on base flux endpoint', function (): void {
        Http::fake();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'fal/flux-2-pro',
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

    it('returns 422 when model is unknown', function (): void {
        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'fal/nonexistent-model',
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.model.0', 'Unknown or unsupported model.');
    });

    it('returns 422 with blank prompt', function (): void {
        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'fal/nano-banana-2',
            'prompt' => '   ',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.prompt.0', 'The prompt field is required.');
    });

    it('returns 422 with unsupported quality for banana models', function (): void {
        Http::fake();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'fal/nano-banana-2',
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'quality' => 80,
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });
});
