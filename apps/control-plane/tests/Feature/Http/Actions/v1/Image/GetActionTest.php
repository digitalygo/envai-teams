<?php

declare(strict_types=1);

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Models\User;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Responses\GeneratedImageData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Facades\URL;

beforeEach(function (): void {
    Http::fake();
    $this->user = User::factory()->create();
    $this->actingAs($this->user);
});

describe('Image Status endpoint', function (): void {
    it('returns status for an accepted record', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Accepted;
        $record->user_id = $this->user->getKey();
        $record->save();

        $response = $this->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response
            ->assertStatus(200)
            ->assertJsonStructure([
                'data' => [
                    'id',
                    'status',
                    'provider',
                    'initial_provider',
                    'routed',
                    'model',
                    'created_at',
                    'submitted_at',
                    'completed_at',
                    'expires_at',
                ],
            ])
            ->assertJsonPath('data.id', (string) $record->getKey())
            ->assertJsonPath('data.status', 'accepted')
            ->assertJsonPath('data.model', 'google/nano-banana-2')
            ->assertJsonPath('data.provider', 'replicate')
            ->assertJsonPath('data.initial_provider', 'replicate')
            ->assertJsonPath('data.routed', false)
            ->assertJsonMissingPath('data.files');
    });

    it('returns status with result for a succeeded record', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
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
        $record->user_id = $this->user->getKey();
        $record->save();

        $response = $this->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response
            ->assertStatus(200)
            ->assertJsonPath('data.status', 'succeeded')
            ->assertJsonPath('data.result.model', 'google/nano-banana-2')
            ->assertJsonPath('data.result.images.0.source_url', '/storage/generated/01ARZ3NDEK/01ARZ3NDEK_0.jpeg')
            ->assertJsonPath('data.files.0.public_url', '/storage/generated/01ARZ3NDEK/01ARZ3NDEK_0.jpeg')
            ->assertJsonPath('data.files.0.disk', 'public')
            ->assertJsonPath('data.files.0.download_url', fn ($url): bool => is_string($url) && str_starts_with($url, '/api/v1/artifacts/download?'));
    });

    it('adds a fresh signed relative download_url to every file entry on status read', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->provider = 'replicate';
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
                    'mime_type' => 'image/png',
                    'source_url' => 'https://app.example/storage/generated/x/y.png',
                    'format' => 'png',
                ],
            ],
        ];
        $record->result_files = [
            [
                'disk' => 'public',
                'path' => 'generated/x/y.png',
                'mime_type' => 'image/png',
                'size' => 5,
                'public_url' => 'https://app.example/storage/generated/x/y.png',
            ],
            [
                'disk' => 'local',
                'path' => 'generated/x/z.svg',
                'mime_type' => 'image/svg+xml',
                'size' => 42,
                'download_url' => '/api/v1/artifacts/download?expires=111&path=generated%2Fx%2Fz.svg&signature=stale-signature',
            ],
        ];
        $record->user_id = $this->user->getKey();
        $record->save();

        $response = $this->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response->assertStatus(200);

        $pngDownloadUrl = (string) $response->json('data.files.0.download_url');
        expect($pngDownloadUrl)->toStartWith('/api/v1/artifacts/download?');
        expect($pngDownloadUrl)->toContain('path=generated%2Fx%2Fy.png');
        expect($pngDownloadUrl)->toContain('expires=');
        expect($pngDownloadUrl)->toContain('signature=');
        expect(URL::hasValidRelativeSignature(Request::create($pngDownloadUrl)))->toBeTrue();

        $staleSvgUrl = '/api/v1/artifacts/download?expires=111&path=generated%2Fx%2Fz.svg&signature=stale-signature';
        $svgDownloadUrl = (string) $response->json('data.files.1.download_url');
        expect($svgDownloadUrl)->not->toBe($staleSvgUrl);
        expect($svgDownloadUrl)->toContain('path=generated%2Fx%2Fz.svg');
        expect(URL::hasValidRelativeSignature(Request::create($svgDownloadUrl)))->toBeTrue();

        $response
            ->assertJsonPath('data.files.0.disk', 'public')
            ->assertJsonPath('data.files.0.path', 'generated/x/y.png')
            ->assertJsonPath('data.files.0.mime_type', 'image/png')
            ->assertJsonPath('data.files.0.size', 5)
            ->assertJsonPath('data.files.0.public_url', 'https://app.example/storage/generated/x/y.png')
            ->assertJsonPath('data.result.images.0.source_url', 'https://app.example/storage/generated/x/y.png');

        $stored = $record->fresh();
        expect($stored->result_files[0])->not->toHaveKey('download_url');
        expect($stored->result_files[1]['download_url'])->toBe($staleSvgUrl);
    });

    it('serves the rendered files download_url end-to-end through the signed route', function (): void {
        Storage::fake('local');
        $svgContent = '<svg xmlns="http://www.w3.org/2000/svg"><rect width="10" height="10"/></svg>';
        Storage::disk('local')->put('generated/x/z.svg', $svgContent);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Succeeded;
        $record->submitted_at = now();
        $record->completed_at = now();
        $record->result_files = [
            [
                'disk' => 'local',
                'path' => 'generated/x/z.svg',
                'mime_type' => 'image/svg+xml',
                'size' => strlen($svgContent),
            ],
        ];
        $record->user_id = $this->user->getKey();
        $record->save();

        $statusResponse = $this->getJson("/api/v1/images/generations/{$record->getKey()}");
        $statusResponse->assertStatus(200);

        $downloadUrl = (string) $statusResponse->json('data.files.0.download_url');
        expect($downloadUrl)->toStartWith('/api/v1/artifacts/download?');

        $downloadResponse = $this->get($downloadUrl);

        $downloadResponse->assertSuccessful();
        expect($downloadResponse->content())->toBe($svgContent);
    });

    it('omits files when result_files is empty', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Succeeded;
        $record->submitted_at = now();
        $record->completed_at = now();
        $record->result_files = [];
        $record->user_id = $this->user->getKey();
        $record->save();

        $this->getJson("/api/v1/images/generations/{$record->getKey()}")
            ->assertStatus(200)
            ->assertJsonMissingPath('data.files');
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
        $record->user_id = $this->user->getKey();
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
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $record->user_id = $this->user->getKey();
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
            ->assertJsonPath('data.result.images.0.format', 'png');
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
        $record->user_id = $this->user->getKey();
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
        $record->user_id = $this->user->getKey();
        $record->save();

        $response = $this->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response
            ->assertStatus(200)
            ->assertJsonMissingPath('data.price');
    });

    it('includes usage, cost_usd and duration_ms when set on a terminal record', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Succeeded;
        $record->submitted_at = now();
        $record->completed_at = now();
        $record->usage = [
            'schema_version' => 1,
            'attempts_total' => 1,
            'attempts_priced' => 1,
        ];
        $record->cost_usd = 0.067;
        $record->duration_ms = 4200;
        $record->user_id = $this->user->getKey();
        $record->save();

        $response = $this->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response
            ->assertStatus(200)
            ->assertJsonPath('data.usage.schema_version', 1)
            ->assertJsonPath('data.usage.attempts_total', 1)
            ->assertJsonPath('data.usage.attempts_priced', 1)
            ->assertJsonPath('data.cost_usd', 0.067)
            ->assertJsonPath('data.duration_ms', 4200);
    });

    it('omits usage, cost_usd and duration_ms when not set', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Succeeded;
        $record->submitted_at = now();
        $record->completed_at = now();
        $record->user_id = $this->user->getKey();
        $record->save();

        $response = $this->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response
            ->assertStatus(200)
            ->assertJsonMissingPath('data.usage')
            ->assertJsonMissingPath('data.cost_usd')
            ->assertJsonMissingPath('data.duration_ms');
    });

    it('shows routed false with initial_provider when only one provider used across attempts', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
        $record->completed_at = now();
        $record->user_id = $this->user->getKey();
        $record->save();

        $attempt1 = new ImageGenerationAttemptRecord;
        $attempt1->request_id = (string) $record->getKey();
        $attempt1->attempt_number = 1;
        $attempt1->provider = 'replicate';
        $attempt1->model = 'replicate/google/nano-banana-2';
        $attempt1->canonical_model = 'google/nano-banana-2';
        $attempt1->callback_token = 'token-1';
        $attempt1->status = GenerationStatus::Failed;
        $attempt1->submitted_at = now();
        $attempt1->completed_at = now();
        $attempt1->request_payload = [];
        $attempt1->effective_payload = [];
        $attempt1->save();

        $attempt2 = new ImageGenerationAttemptRecord;
        $attempt2->request_id = (string) $record->getKey();
        $attempt2->attempt_number = 2;
        $attempt2->provider = 'replicate';
        $attempt2->model = 'replicate/google/nano-banana-2';
        $attempt2->canonical_model = 'google/nano-banana-2';
        $attempt2->callback_token = 'token-2';
        $attempt2->status = GenerationStatus::Failed;
        $attempt2->submitted_at = now();
        $attempt2->completed_at = now();
        $attempt2->request_payload = [];
        $attempt2->effective_payload = [];
        $attempt2->save();

        $record->update(['current_attempt_id' => (string) $attempt2->getKey()]);

        $response = $this->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response
            ->assertStatus(200)
            ->assertJsonPath('data.provider', 'replicate')
            ->assertJsonPath('data.initial_provider', 'replicate')
            ->assertJsonPath('data.routed', false);
    });

    it('shows routed true when fallback switched from openai to replicate', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $record->user_id = $this->user->getKey();
        $record->save();

        $attempt1 = new ImageGenerationAttemptRecord;
        $attempt1->request_id = (string) $record->getKey();
        $attempt1->attempt_number = 1;
        $attempt1->provider = 'openai';
        $attempt1->model = 'openai/google/nano-banana-2';
        $attempt1->canonical_model = 'google/nano-banana-2';
        $attempt1->callback_token = 'token-1';
        $attempt1->status = GenerationStatus::Failed;
        $attempt1->submitted_at = now();
        $attempt1->completed_at = now();
        $attempt1->error_payload = ['code' => 'provider_5xx', 'message' => 'OpenAI failed'];
        $attempt1->request_payload = [];
        $attempt1->effective_payload = [];
        $attempt1->save();

        $attempt2 = new ImageGenerationAttemptRecord;
        $attempt2->request_id = (string) $record->getKey();
        $attempt2->attempt_number = 2;
        $attempt2->provider = 'replicate';
        $attempt2->model = 'replicate/google/nano-banana-2';
        $attempt2->canonical_model = 'google/nano-banana-2';
        $attempt2->callback_token = 'token-2';
        $attempt2->status = GenerationStatus::Processing;
        $attempt2->submitted_at = now();
        $attempt2->request_payload = [];
        $attempt2->effective_payload = [];
        $attempt2->save();

        $record->update(['current_attempt_id' => (string) $attempt2->getKey()]);

        $response = $this->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response
            ->assertStatus(200)
            ->assertJsonPath('data.provider', 'replicate')
            ->assertJsonPath('data.initial_provider', 'openai')
            ->assertJsonPath('data.routed', true);
    });
});
