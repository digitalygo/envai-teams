<?php

declare(strict_types=1);

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\GenerationStatus;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Str;

beforeEach(function (): void {
    Http::fake();
});

describe('Image Generate endpoint', function (): void {
    it('accepts and processes a valid generation request', function (): void {
        Http::fake([
            'api.replicate.com/*' => Http::response([
                'id' => 'pred_'.Str::random(16),
                'status' => 'starting',
                'version' => 'google/nano-banana-2',
            ], 201),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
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
            ->assertJsonPath('data.provider', 'replicate');

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'google/nano-banana-2')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->status)->toBeInstanceOf(GenerationStatus::class);
        expect($record->provider)->toBe('replicate');
    });

    it('accepts a request with all optional fields', function (): void {
        $img = imagecreatetruecolor(1, 1);
        imagefill($img, 0, 0, imagecolorallocate($img, 0, 0, 0));
        ob_start();
        imagepng($img);
        $pngBinary = ob_get_clean();
        imagedestroy($img);
        $base64 = base64_encode($pngBinary);

        Http::fake([
            'api.replicate.com/*' => Http::response([
                'id' => 'pred_'.Str::random(16),
                'status' => 'processing',
                'version' => 'black-forest-labs/flux-2-max',
            ], 201),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'black-forest-labs/flux-2-max',
            'prompt' => 'A cyberpunk city at night',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                [
                    'type' => 'base64',
                    'payload' => $base64,
                    'reference' => 'style_ref',
                    'mime_type' => 'image/png',
                ],
            ],
            'resolution' => '2k',
            'aspect_ratio' => '16:9',
            'format' => 'webp',
            'quality' => 90,
            'model_settings' => [
                'safety_tolerance' => 2,
                'seed' => 42,
            ],
        ]);

        $response->assertStatus(202);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'black-forest-labs/flux-2-max')
            ->first();

        expect($record)->not->toBeNull();
    });

    it('returns 422 with unknown model', function (): void {
        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'unknown-org/unknown-model',
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.model.0', 'Unknown or unsupported model.');
    });

    it('returns 422 with blank prompt after trim', function (): void {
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

    it('returns 422 with unknown top-level field', function (): void {
        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'unknown_field' => 'should be rejected',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.unknown_field.0', "The 'unknown_field' field is not recognized.");
    });

    it('returns 422 with unsupported resolution for model without resolution support', function (): void {
        Http::fake([
            'api.replicate.com/*' => Http::response([
                'id' => 'pred_'.Str::random(16),
                'status' => 'processing',
                'version' => 'openai/gpt-image-1.5',
            ], 201),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'openai/gpt-image-1.5',
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'resolution' => '2k',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('returns 422 with unsupported quality for model without quality support', function (): void {
        Http::fake([
            'api.replicate.com/*' => Http::response([
                'id' => 'pred_'.Str::random(16),
                'status' => 'processing',
                'version' => 'google/nano-banana-2',
            ], 201),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'quality' => 80,
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('returns 422 with missing required fields', function (): void {
        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });
});
