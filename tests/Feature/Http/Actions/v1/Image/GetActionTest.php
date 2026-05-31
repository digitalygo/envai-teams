<?php

declare(strict_types=1);

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Responses\GeneratedImageData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Storage;

beforeEach(function (): void {
    Http::fake();
});

describe('Image Status endpoint', function (): void {
    it('returns status for an accepted record', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $response = $this->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response
            ->assertStatus(200)
            ->assertJsonStructure([
                'data' => [
                    'id',
                    'status',
                    'provider',
                    'model',
                    'created_at',
                    'submitted_at',
                    'completed_at',
                    'expires_at',
                ],
            ])
            ->assertJsonPath('data.id', (string) $record->getKey())
            ->assertJsonPath('data.status', 'accepted')
            ->assertJsonPath('data.model', 'google/nano-banana-2');
    });

    it('returns status with result for a succeeded record', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $record->status = GenerationStatus::Succeeded;
        $record->submitted_at = now();
        $record->completed_at = now();
        $record->result_payload = [
            'model' => 'google/nano-banana-2',
            'provider' => 'replicate',
            'prompt' => 'Test prompt',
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
                'path' => 'generated/01ARZ3NDEK/01ARZ3NDEK_0.jpeg',
                'mime_type' => 'image/jpeg',
                'size' => 12345,
                'public_url' => '/storage/generated/01ARZ3NDEK/01ARZ3NDEK_0.jpeg',
            ],
        ];
        $record->save();

        $response = $this->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response
            ->assertStatus(200)
            ->assertJsonPath('data.status', 'succeeded')
            ->assertJsonPath('data.result.model', 'google/nano-banana-2')
            ->assertJsonPath('data.result.images.0.source_url', '/storage/generated/01ARZ3NDEK/01ARZ3NDEK_0.jpeg')
            ->assertJsonPath('data.files.0.public_url', '/storage/generated/01ARZ3NDEK/01ARZ3NDEK_0.jpeg')
            ->assertJsonPath('data.files.0.disk', 'public');
    });

    it('returns status with error for a failed record', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
        $record->completed_at = now();
        $record->error_payload = [
            'code' => 'replicate_error',
            'message' => 'Image generation failed',
            'meta' => [
                'replicate_status' => 'failed',
                'error_hash' => hash('sha256', 'NSFW content detected'),
            ],
        ];
        $record->save();

        $response = $this->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response
            ->assertStatus(200)
            ->assertJsonPath('data.status', 'failed')
            ->assertJsonPath('data.error.code', 'replicate_error')
            ->assertJsonPath('data.error.message', 'Image generation failed')
            ->assertJsonPath('data.error.meta.error_hash', hash('sha256', 'NSFW content detected'));
    });

    it('returns status with completed_at and result after terminal lifecycle update', function (): void {
        Event::fake();
        Storage::fake('public');

        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $record->save();

        $transitionService = app(StateTransitionService::class);
        $finalizer = app(ResultFinalizer::class);

        $update = new LifecycleUpdateData(
            status: GenerationStatus::Succeeded,
            response: new ImageGenerationResponseData(
                model: 'google/nano-banana-2',
                provider: 'replicate',
                prompt: 'A beautiful sunset landscape',
                images: [
                    new GeneratedImageData(
                        providerAssetId: 'asset-1',
                        mimeType: 'image/jpeg',
                        binaryPayload: 'sunset-binary-data',
                        sourceUrl: null,
                        format: 'jpeg',
                    ),
                ],
            ),
        );

        $transitionService->applyLifecycleUpdate($record, $update, 'webhook');
        $finalizer->finalize($record, $update);

        $response = $this->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response
            ->assertStatus(200)
            ->assertJsonPath('data.status', 'succeeded')
            ->assertJsonPath('data.completed_at', fn ($completedAt) => $completedAt !== null)
            ->assertJsonPath('data.result.model', 'google/nano-banana-2')
            ->assertJsonPath('data.result.prompt', 'A beautiful sunset landscape')
            ->assertJsonPath('data.result.images.0.format', 'jpeg');
    });

    it('returns 404 for non-existent record', function (): void {
        $response = $this->getJson('/api/v1/images/generations/non-existent-id');

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('includes price in response when price fields are set', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Succeeded;
        $record->submitted_at = now();
        $record->completed_at = now();
        $record->price_amount_micros = 67_000;
        $record->price_currency = 'USD';
        $record->price_source = 'calculated';
        $record->result_payload = [
            'model' => 'google/nano-banana-2',
            'provider' => 'replicate',
            'prompt' => 'Test',
            'images' => [],
        ];
        $record->save();

        $response = $this->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response
            ->assertStatus(200)
            ->assertJsonPath('data.price.amount', '0.067000')
            ->assertJsonPath('data.price.currency', 'USD')
            ->assertJsonPath('data.price.source', 'calculated');
    });

    it('omits price in response when no price is set', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->status = GenerationStatus::Succeeded;
        $record->submitted_at = now();
        $record->completed_at = now();
        $record->result_payload = [
            'model' => 'google/nano-banana-2',
            'provider' => 'replicate',
            'prompt' => 'Test',
            'images' => [],
        ];
        $record->save();

        $response = $this->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response
            ->assertStatus(200)
            ->assertJsonMissingPath('data.price');
    });
});
