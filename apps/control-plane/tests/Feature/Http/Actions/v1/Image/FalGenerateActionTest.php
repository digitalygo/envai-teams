<?php

declare(strict_types=1);

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\GenerationStatus;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Http;
use Tests\Support\InteractsWithMediaTenancy;

uses(InteractsWithMediaTenancy::class);

beforeEach(function (): void {
    Http::fake(['https://example.com/webhook' => Http::response('', 204)]);
    config()->set('services.fal.api_key', 'test-fal-key');
    $this->prepareMediaProject();
});

describe('Fal Image Generate endpoint', function (): void {
    it('accepts a valid generation request for google/nano-banana-2 via fal', function (): void {
        Http::fake([
            'queue.fal.run/*' => Http::response([
                'request_id' => 'req-fal-integration',
                'response_url' => 'https://queue.fal.run/fal-ai/nano-banana-2/requests/req-fal-integration',
                'status_url' => 'https://queue.fal.run/fal-ai/nano-banana-2/requests/req-fal-integration/status',
            ], 200),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'providers' => ['fal'],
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
            ->assertJsonPath('data.model', 'google/nano-banana-2')
            ->assertJsonPath('data.provider', 'fal');

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'google/nano-banana-2')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->status)->toBeInstanceOf(GenerationStatus::class);
        expect($record->provider)->toBe('fal');
    });

    it('accepts a request for google/nano-banana-pro via fal with resolution and aspect_ratio', function (): void {
        Http::fake([
            'queue.fal.run/*' => Http::response([
                'request_id' => 'req-fal-pro',
                'status_url' => 'https://queue.fal.run/fal-ai/nano-banana-pro/requests/req-fal-pro/status',
            ], 200),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-pro',
            'providers' => ['fal'],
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
            ->where('model', 'google/nano-banana-pro')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->provider)->toBe('fal');
        expect($record->effective_payload['resolution'])->toBe('2k');
    });

    it('accepts a request for flux/flux-2-pro via fal with dimensions', function (): void {
        Http::fake([
            'queue.fal.run/*' => Http::response([
                'request_id' => 'req-fal-flux',
                'status_url' => 'https://queue.fal.run/fal-ai/flux-2-pro/requests/req-fal-flux/status',
            ], 200),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'flux/flux-2-pro',
            'providers' => ['fal'],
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
            ->where('model', 'flux/flux-2-pro')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->provider)->toBe('fal');
    });

    it('accepts a request for flux/flux-schnell via fal', function (): void {
        Http::fake([
            'queue.fal.run/*' => Http::response([
                'request_id' => 'req-fal-schnell',
                'status_url' => 'https://queue.fal.run/fal-ai/flux/schnell/requests/req-fal-schnell/status',
            ], 200),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'flux/flux-schnell',
            'providers' => ['fal'],
            'prompt' => 'A quick sketch of a cat',
            'webhook_url' => 'https://example.com/webhook',
            'dimensions' => ['width' => 512, 'height' => 512],
        ]);

        $response->assertStatus(202);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'flux/flux-schnell')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->provider)->toBe('fal');
    });

    it('adapts resolution to dimensions for flux models that support explicit dimensions', function (): void {
        Http::fake([
            'queue.fal.run/fal-ai/flux-2-pro*' => Http::response([
                'request_id' => 'req-flux-2-pro',
            ], 200),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'flux/flux-2-pro',
            'providers' => ['fal'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'resolution' => '2k',
        ]);

        $response
            ->assertStatus(202);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'flux/flux-2-pro')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->effective_payload['dimensions'])->not->toBeNull();
        expect($record->effective_payload['dimensions']['width'])->toBeGreaterThan(0);
        expect($record->effective_payload['dimensions']['height'])->toBeGreaterThan(0);
    });

    it('routes to edit driver when input_images present for fal banana', function (): void {
        $png = base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', true);

        Http::fake([
            'queue.fal.run/fal-ai/nano-banana-2/edit*' => Http::response([
                'request_id' => 'req-fal-edit',
                'response_url' => 'https://queue.fal.run/fal-ai/nano-banana-2/edit/requests/req-fal-edit',
                'status_url' => 'https://queue.fal.run/fal-ai/nano-banana-2/edit/requests/req-fal-edit/status',
            ], 200),
            'example.com/*' => Http::response($png, 200, ['Content-Type' => 'image/jpeg']),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'providers' => ['fal'],
            'prompt' => 'Edit this image with a sunset background',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                ['type' => 'url', 'payload' => 'https://example.com/img.jpg'],
            ],
        ]);

        $response
            ->assertStatus(202)
            ->assertJsonPath('data.model', 'google/nano-banana-2')
            ->assertJsonPath('data.provider', 'fal');

        Http::assertSent(function (Request $request): bool {
            return str_contains($request->url(), '/fal-ai/nano-banana-2/edit')
                && isset($request->data()['image_urls'])
                && is_array($request->data()['image_urls'])
                && str_starts_with($request->data()['image_urls'][0], 'data:');
        });

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'google/nano-banana-2')
            ->orderBy('created_at', 'desc')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->provider)->toBe('fal');
        expect($record->model_driver)->toContain('Edit');
    });

    it('returns 422 with input_images on fal flux endpoint', function (): void {
        Http::fake();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'flux/flux-2-pro',
            'providers' => ['fal'],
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
            'model' => 'google/nano-banana-2',
            'prompt' => '   ',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.prompt.0', 'The prompt field is required.');
    });

    it('returns 422 with unsupported quality for fal banana models', function (): void {
        Http::fake();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'providers' => ['fal'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'quality' => 80,
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });
});
