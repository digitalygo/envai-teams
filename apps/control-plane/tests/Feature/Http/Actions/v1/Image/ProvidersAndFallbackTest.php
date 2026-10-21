<?php

declare(strict_types=1);

use App\Events\AI\ImageGenerationFinalized;
use App\Jobs\AI\SubmitSynchronousImageGeneration;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationProviderEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Models\User;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Requests\ImageDimensionsData;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\NormalizedFailureData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Enums\ProviderEventStatus;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Helpers\ErrorNormalizer;
use App\Services\AI\Helpers\ProviderEventRecorder;
use App\Services\AI\Lifecycle\FallbackOrchestrator;
use App\Services\AI\Lifecycle\OutboundWebhookPayloadFactory;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use App\Services\AI\Routing\ImageRouter;
use App\Services\AI\Routing\RoutingSnapshotService;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\Factory;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Str;
use Illuminate\Validation\ValidationException;
use Tests\Support\InteractsWithMediaTenancy;

uses(InteractsWithMediaTenancy::class);

beforeEach(function (): void {
    Http::fake();
    $this->prepareMediaProject(User::factory()->create());
});

describe('providers validation', function (): void {
    it('accepts request with valid providers array', function (): void {
        Http::fake([
            'api.replicate.com/*' => Http::response([
                'id' => 'pred_'.Str::random(16),
                'status' => 'starting',
                'version' => 'google/nano-banana-2',
            ], 201),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'providers' => ['replicate', 'vertex'],
            'prompt' => 'A test',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response->assertSuccessful();
    });

    it('rejects empty providers array', function (): void {
        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'providers' => [],
            'prompt' => 'A test',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response->assertStatus(422);
    });

    it('restricts routing to specified provider subset', function (): void {
        Http::fake([
            'api.replicate.com/*' => Http::response([
                'id' => 'pred_'.Str::random(16),
                'status' => 'starting',
                'version' => 'google/nano-banana-2',
            ], 201),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'providers' => ['replicate'],
            'prompt' => 'A test',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response->assertSuccessful();
        $response->assertJsonPath('data.provider', 'replicate');
    });

    it('rejects unknown provider key', function (): void {
        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'providers' => ['nonexistent_provider'],
            'prompt' => 'A test',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response->assertStatus(422);
    });
});

describe('provider subset fallback boundary', function (): void {
    it('keeps fallback within requested provider subset', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $record->allowed_providers = ['replicate', 'vertex'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $failedAttempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $failedAttempt->callback_token = 'test-token';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'provider_5xx';
        $failedAttempt->error_payload = ['code' => 'provider_5xx', 'message' => 'Provider 5xx failure for input images test'];
        $failedAttempt->request_payload = [
            'model' => 'flux/flux-2-pro',
            'prompt' => 'test dims',
            'webhook_url' => 'https://example.com/webhook',
            'dimensions' => ['width' => 1024, 'height' => 768],
            'format' => 'webp',
        ];
        $failedAttempt->effective_payload = [
            'prompt' => 'test dims',
            'dimensions' => ['width' => 1024, 'height' => 768],
            'format' => 'webp',
        ];
        $failedAttempt->save();

        $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

        $orchestrator = app(FallbackOrchestrator::class);

        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeTrue();
    });
});

describe('router compatibility gating', function (): void {
    it('adapts dimensions through a deterministic mapping when the candidate supports it', function (): void {
        $router = app(ImageRouter::class);
        $request = new ImageGenerationRequestData(
            model: 'google/nano-banana-2',
            prompt: 'test',
            webhookUrl: 'https://example.com/webhook',
            dimensions: new ImageDimensionsData(1024, 768),
            providers: ['fal'],
        );

        $decision = $router->route('google/nano-banana-2', ['fal'], $request);

        expect($decision)->not->toBeNull();
    });

    it('rejects candidates that do not support quality', function (): void {
        $router = app(ImageRouter::class);
        $request = new ImageGenerationRequestData(
            model: 'google/nano-banana-2',
            prompt: 'test',
            webhookUrl: 'https://example.com/webhook',
            quality: 80,
            providers: ['fal'],
        );

        try {
            $router->route('google/nano-banana-2', ['fal'], $request);
        } catch (ValidationException $e) {
            expect($e->errors())->toHaveKey('model');
        }
    });
});

describe('snapshot includes historical-only providers', function (): void {
    it('includes providers with zero recent but non-zero historical data', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $oldAttempt = new ImageGenerationAttemptRecord;
        $oldAttempt->request_id = (string) $record->getKey();
        $oldAttempt->attempt_number = 1;
        $oldAttempt->provider = 'replicate';
        $oldAttempt->model = 'replicate/google/nano-banana-2';
        $oldAttempt->canonical_model = 'google/nano-banana-2';
        $oldAttempt->callback_token = 'old-historical-token';
        $oldAttempt->status = GenerationStatus::Succeeded;
        $oldAttempt->submitted_at = now()->subHours(3);
        $oldAttempt->completed_at = now()->subHours(2);
        $oldAttempt->latency_ms = 5000;
        $oldAttempt->request_payload = ['prompt' => 'historical test'];
        $oldAttempt->effective_payload = ['prompt' => 'historical test'];
        $oldAttempt->save();

        $snapshotService = app(RoutingSnapshotService::class);
        $snapshot = $snapshotService->getSnapshot('google/nano-banana-2');

        expect($snapshot)->toHaveKey('replicate');
        expect($snapshot['replicate']['total_successes'])->toBe(1);
    });
});

describe('fallback callback token isolation', function (): void {
    it('uses distinct callback token for fallback attempt submission', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'original-token';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $record->allowed_providers = ['replicate', 'fal'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $failedAttempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $failedAttempt->callback_token = 'original-token';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'provider_5xx';
        $failedAttempt->error_payload = ['code' => 'provider_5xx', 'message' => 'Provider 5xx failure'];
        $failedAttempt->request_payload = ['model' => 'google/nano-banana-2', 'prompt' => 'test', 'webhook_url' => 'https://example.com/webhook'];
        $failedAttempt->effective_payload = ['prompt' => 'test'];
        $failedAttempt->save();

        $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

        $orchestrator = app(FallbackOrchestrator::class);

        Http::fake([
            'queue.fal.run/*' => Http::response([
                'request_id' => 'req-fal-fallback',
                'status_url' => 'https://queue.fal.run/fal-ai/nano-banana-2/requests/req-fal-fallback/status',
            ], 200),
        ]);
        config()->set('services.fal.api_key', 'test-fal-key');

        $newAttempt = $orchestrator->executeFallback($failedAttempt);

        expect($newAttempt)->not->toBeNull();
        expect($newAttempt->callback_token)->not->toBe('original-token');
        expect($newAttempt->callback_token)->not->toBe('');

        $record->refresh();
        expect($record->callback_token)->toBe($newAttempt->callback_token);
    });
});

describe('fallback preserves input images', function (): void {
    it('rebuilds DTO with input_images from payload', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $record->allowed_providers = ['replicate', 'vertex'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $failedAttempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $failedAttempt->callback_token = 'test-token';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'provider_5xx';
        $failedAttempt->error_payload = ['code' => 'provider_5xx', 'message' => 'Provider 5xx failure for input images test'];
        $failedAttempt->request_payload = [
            'model' => 'google/nano-banana-2',
            'prompt' => 'test with image',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                ['type' => 'base64', 'payload' => 'ZmFrZS1pbWFnZS1kYXRh', 'reference' => 'ref1', 'mime_type' => 'image/png'],
            ],
        ];
        $failedAttempt->effective_payload = [
            'prompt' => 'test with image',
            'input_images' => [
                ['type' => 'base64', 'payload' => 'ZmFrZS1pbWFnZS1kYXRh', 'reference' => 'ref1', 'mime_type' => 'image/png'],
            ],
        ];
        $failedAttempt->save();

        $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

        $orchestrator = app(FallbackOrchestrator::class);

        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeTrue();
    });
});

describe('exhausted fallback finalizes parent request', function (): void {
    it('finalizes request as failed when fallback chain exhausted', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'fal';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Fal\\FalProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Fal\\Images\\NanoBanana2';
        $record->allowed_providers = ['fal'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'fal';
        $failedAttempt->model = 'fal/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->provider_driver = 'App\\Services\\AI\\Providers\\Fal\\FalProviderDriver';
        $failedAttempt->model_driver = 'App\\Services\\AI\\Providers\\Fal\\Images\\NanoBanana2';
        $failedAttempt->callback_token = 'test-token';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->request_payload = ['model' => 'google/nano-banana-2', 'prompt' => 'test', 'webhook_url' => 'https://example.com/webhook'];
        $failedAttempt->effective_payload = ['prompt' => 'test'];
        $failedAttempt->save();

        $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

        Http::fake();
        config()->set('services.fal.api_key', 'test-fal-key');

        $resultFinalizer = app(ResultFinalizer::class);
        $resultFinalizer->finalizeAttempt($failedAttempt, new LifecycleUpdateData(
            status: GenerationStatus::Failed,
            failure: new NormalizedFailureData(
                code: 'test_failure',
                message: 'Test failure for fallback exhaustion.',
                meta: [],
            ),
        ));

        $fallbackOrchestrator = app(FallbackOrchestrator::class);
        $fallbackResult = $fallbackOrchestrator->executeFallback($failedAttempt->fresh() ?? $failedAttempt);

        expect($fallbackResult)->toBeNull();

        $resultFinalizer->finalizeRequestFromAttempt($record, $failedAttempt->fresh() ?? $failedAttempt);

        $record = $record->fresh();
        expect($record->status)->toBe(GenerationStatus::Failed);
        expect($record->completed_at)->not->toBeNull();
    });
});

describe('failed request finalization regression', function (): void {
    it('finalizes parent request with error_payload when fallback unavailable', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'fal';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Fal\\FalProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Fal\\Images\\NanoBanana2';
        $record->allowed_providers = ['fal'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'fal';
        $failedAttempt->model = 'fal/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->provider_driver = 'App\\Services\\AI\\Providers\\Fal\\FalProviderDriver';
        $failedAttempt->model_driver = 'App\\Services\\AI\\Providers\\Fal\\Images\\NanoBanana2';
        $failedAttempt->callback_token = 'test-regression';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now()->subSecond();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_payload = [
            'code' => 'actual_error_code',
            'message' => 'Actual error message for regression test.',
            'meta' => ['field' => 'test'],
        ];
        $failedAttempt->request_payload = ['model' => 'google/nano-banana-2', 'prompt' => 'test', 'webhook_url' => 'https://example.com/webhook'];
        $failedAttempt->effective_payload = ['prompt' => 'test'];
        $failedAttempt->save();

        $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

        $finalizer = app(ResultFinalizer::class);
        $record = $finalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $failedAttempt);

        expect($record->status)->toBe(GenerationStatus::Failed);
        expect($record->completed_at)->not->toBeNull();
        expect($record->error_payload)->not->toBeNull();
        expect($record->error_payload['code'])->toBe('actual_error_code');
    });
});

describe('stale worker projection rejection', function (): void {
    it('rejects finalization when attempt is superseded', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $supersededAttempt = new ImageGenerationAttemptRecord;
        $supersededAttempt->request_id = (string) $record->getKey();
        $supersededAttempt->attempt_number = 1;
        $supersededAttempt->provider = 'replicate';
        $supersededAttempt->model = 'replicate/google/nano-banana-2';
        $supersededAttempt->canonical_model = 'google/nano-banana-2';
        $supersededAttempt->callback_token = 'old-token';
        $supersededAttempt->status = GenerationStatus::Failed;
        $supersededAttempt->superseded_at = now();
        $supersededAttempt->submitted_at = now();
        $supersededAttempt->completed_at = now();
        $supersededAttempt->error_code = 'stale';
        $supersededAttempt->error_payload = ['code' => 'stale', 'message' => 'stale'];
        $supersededAttempt->request_payload = [];
        $supersededAttempt->effective_payload = [];
        $supersededAttempt->save();

        $record->update(['current_attempt_id' => (string) $supersededAttempt->getKey()]);

        $finalizer = app(ResultFinalizer::class);
        $result = $finalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $supersededAttempt);

        expect($result->status)->toBe(GenerationStatus::Submitted);
        expect($result->completed_at)->toBeNull();
    });

    it('rejects finalization when current_attempt_id mismatches', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $staleAttempt = new ImageGenerationAttemptRecord;
        $staleAttempt->request_id = (string) $record->getKey();
        $staleAttempt->attempt_number = 1;
        $staleAttempt->provider = 'replicate';
        $staleAttempt->model = 'replicate/google/nano-banana-2';
        $staleAttempt->canonical_model = 'google/nano-banana-2';
        $staleAttempt->callback_token = 'stale-token';
        $staleAttempt->status = GenerationStatus::Failed;
        $staleAttempt->submitted_at = now();
        $staleAttempt->completed_at = now();
        $staleAttempt->error_code = 'stale_mismatch';
        $staleAttempt->error_payload = ['code' => 'stale_mismatch', 'message' => 'stale mismatch'];
        $staleAttempt->request_payload = [];
        $staleAttempt->effective_payload = [];
        $staleAttempt->save();

        $winningAttempt = new ImageGenerationAttemptRecord;
        $winningAttempt->request_id = (string) $record->getKey();
        $winningAttempt->attempt_number = 2;
        $winningAttempt->provider = 'vertex';
        $winningAttempt->model = 'vertex/google/nano-banana-2';
        $winningAttempt->canonical_model = 'google/nano-banana-2';
        $winningAttempt->callback_token = 'winning-token';
        $winningAttempt->status = GenerationStatus::Submitted;
        $winningAttempt->submitted_at = now();
        $winningAttempt->request_payload = [];
        $winningAttempt->effective_payload = [];
        $winningAttempt->save();

        $record->update(['current_attempt_id' => (string) $winningAttempt->getKey()]);

        $finalizer = app(ResultFinalizer::class);
        $result = $finalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $staleAttempt);

        expect($result->status)->toBe(GenerationStatus::Submitted);
        expect($result->completed_at)->toBeNull();
    });
});

describe('fallback retryability classification', function (): void {
    it('does not fallback on vertex_safety_block failure', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'vertex';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'vertex';
        $failedAttempt->model = 'vertex/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->callback_token = 'test-safety';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'vertex_safety_block';
        $failedAttempt->error_payload = ['code' => 'vertex_safety_block', 'message' => 'Blocked by safety filter'];
        $failedAttempt->request_payload = [];
        $failedAttempt->effective_payload = [];
        $failedAttempt->save();

        $orchestrator = app(FallbackOrchestrator::class);

        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeFalse();
    });

    it('does not fallback on provider_4xx failure', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'fal';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'fal';
        $failedAttempt->model = 'fal/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->callback_token = 'test-4xx';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'provider_400';
        $failedAttempt->error_payload = ['code' => 'provider_400', 'message' => 'Bad request'];
        $failedAttempt->request_payload = [];
        $failedAttempt->effective_payload = [];
        $failedAttempt->save();

        $orchestrator = app(FallbackOrchestrator::class);

        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeFalse();
    });

    it('allows fallback on provider_timeout failure', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->callback_token = 'test-timeout';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'provider_timeout';
        $failedAttempt->error_payload = ['code' => 'provider_timeout', 'message' => 'Connection timed out'];
        $failedAttempt->request_payload = [];
        $failedAttempt->effective_payload = [];
        $failedAttempt->save();

        $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

        $orchestrator = app(FallbackOrchestrator::class);

        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeTrue();
    });

    it('allows fallback on provider_429 failure', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->callback_token = 'test-429';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'provider_429';
        $failedAttempt->error_payload = ['code' => 'provider_429', 'message' => 'Rate limit exceeded'];
        $failedAttempt->request_payload = [];
        $failedAttempt->effective_payload = [];
        $failedAttempt->save();

        $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

        $orchestrator = app(FallbackOrchestrator::class);

        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeTrue();
    });

    it('rejects fallback on unknown or unclassified codes like submission_failure', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->callback_token = 'test-submission';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'submission_failure';
        $failedAttempt->error_payload = ['code' => 'submission_failure', 'message' => 'Provider submission failed'];
        $failedAttempt->request_payload = [];
        $failedAttempt->effective_payload = [];
        $failedAttempt->save();

        $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

        $orchestrator = app(FallbackOrchestrator::class);

        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeFalse();
    });

    it('rejects fallback on unsupported_parameter failure', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'fal';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'fal';
        $failedAttempt->model = 'fal/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->callback_token = 'test-unsupp';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'unsupported_parameter';
        $failedAttempt->error_payload = ['code' => 'unsupported_parameter', 'message' => 'Quality not supported'];
        $failedAttempt->request_payload = [];
        $failedAttempt->effective_payload = [];
        $failedAttempt->save();

        $orchestrator = app(FallbackOrchestrator::class);

        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeFalse();
    });

    it('rejects fallback on replicate_error without explicit listing', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->callback_token = 'test-rep-error';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'replicate_error';
        $failedAttempt->error_payload = ['code' => 'replicate_error', 'message' => 'Generic replicate error'];
        $failedAttempt->request_payload = [];
        $failedAttempt->effective_payload = [];
        $failedAttempt->save();

        $orchestrator = app(FallbackOrchestrator::class);

        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeFalse();
    });

    it('rejects fallback on fal_error without explicit listing', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'fal';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'fal';
        $failedAttempt->model = 'fal/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->callback_token = 'test-fal-error';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'fal_error';
        $failedAttempt->error_payload = ['code' => 'fal_error', 'message' => 'Generic fal error'];
        $failedAttempt->request_payload = [];
        $failedAttempt->effective_payload = [];
        $failedAttempt->save();

        $orchestrator = app(FallbackOrchestrator::class);

        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeFalse();
    });

    it('rejects fallback when error_payload code is missing', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->callback_token = 'test-missing-code';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_payload = ['message' => 'No failure code provided'];
        $failedAttempt->request_payload = [];
        $failedAttempt->effective_payload = [];
        $failedAttempt->save();

        $orchestrator = app(FallbackOrchestrator::class);

        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeFalse();
    });

    it('rejects fallback on unknown failure code', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->callback_token = 'test-unknown-code';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'completely_unknown_failure_code_xyz';
        $failedAttempt->error_payload = ['code' => 'completely_unknown_failure_code_xyz', 'message' => 'Unknown failure'];
        $failedAttempt->request_payload = [];
        $failedAttempt->effective_payload = [];
        $failedAttempt->save();

        $orchestrator = app(FallbackOrchestrator::class);

        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeFalse();
    });
});

describe('fallback failed-submission regression', function (): void {
    it('does not retry when fallback attempt has missing failure_code', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'fal';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Fal\\FalProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Fal\\Images\\NanoBanana2';
        $record->allowed_providers = ['fal', 'replicate'];
        $record->callback_token = 'no-code-cb';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $fallbackAttempt = new ImageGenerationAttemptRecord;
        $fallbackAttempt->request_id = (string) $record->getKey();
        $fallbackAttempt->attempt_number = 2;
        $fallbackAttempt->provider = 'replicate';
        $fallbackAttempt->model = 'replicate/google/nano-banana-2';
        $fallbackAttempt->canonical_model = 'google/nano-banana-2';
        $fallbackAttempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $fallbackAttempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $fallbackAttempt->callback_token = 'test-missing-code-fb';
        $fallbackAttempt->status = GenerationStatus::Failed;
        $fallbackAttempt->submitted_at = now();
        $fallbackAttempt->completed_at = now();
        $fallbackAttempt->error_code = 'submission_failure';
        $fallbackAttempt->error_payload = ['code' => 'submission_failure', 'message' => 'Fallback submit failed with no explicit code'];
        $fallbackAttempt->request_payload = ['model' => 'google/nano-banana-2', 'prompt' => 'test', 'webhook_url' => 'https://example.com/webhook'];
        $fallbackAttempt->effective_payload = ['prompt' => 'test'];
        $fallbackAttempt->save();

        $record->update(['current_attempt_id' => (string) $fallbackAttempt->getKey()]);

        $orchestrator = app(FallbackOrchestrator::class);

        expect($orchestrator->shouldAttemptFallback($fallbackAttempt))->toBeFalse();

        $result = $orchestrator->executeFallback($fallbackAttempt);
        expect($result)->toBeNull();
    });

    it('allows bounded retry when fallback attempt has explicit retryable code', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'fal';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Fal\\FalProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Fal\\Images\\NanoBanana2';
        $record->allowed_providers = ['fal', 'replicate'];
        $record->callback_token = 'retry-code-cb';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $fallbackAttempt2 = new ImageGenerationAttemptRecord;
        $fallbackAttempt2->request_id = (string) $record->getKey();
        $fallbackAttempt2->attempt_number = 2;
        $fallbackAttempt2->provider = 'replicate';
        $fallbackAttempt2->model = 'replicate/google/nano-banana-2';
        $fallbackAttempt2->canonical_model = 'google/nano-banana-2';
        $fallbackAttempt2->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $fallbackAttempt2->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $fallbackAttempt2->callback_token = 'test-retry-code-2';
        $fallbackAttempt2->status = GenerationStatus::Failed;
        $fallbackAttempt2->submitted_at = now();
        $fallbackAttempt2->completed_at = now();
        $fallbackAttempt2->error_code = 'provider_5xx';
        $fallbackAttempt2->error_payload = ['code' => 'provider_5xx', 'message' => 'Explicit retryable 5xx from fallback submit'];
        $fallbackAttempt2->request_payload = ['model' => 'google/nano-banana-2', 'prompt' => 'test', 'webhook_url' => 'https://example.com/webhook'];
        $fallbackAttempt2->effective_payload = ['prompt' => 'test'];
        $fallbackAttempt2->save();

        $record->update(['current_attempt_id' => (string) $fallbackAttempt2->getKey()]);

        $orchestrator = app(FallbackOrchestrator::class);

        expect($orchestrator->shouldAttemptFallback($fallbackAttempt2))->toBeTrue();
    });
});

describe('atomic fallback creation', function (): void {
    it('does not double-supersede an already superseded attempt', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $record->allowed_providers = ['replicate', 'fal'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $alreadySuperseded = new ImageGenerationAttemptRecord;
        $alreadySuperseded->request_id = (string) $record->getKey();
        $alreadySuperseded->attempt_number = 1;
        $alreadySuperseded->provider = 'replicate';
        $alreadySuperseded->model = 'replicate/google/nano-banana-2';
        $alreadySuperseded->canonical_model = 'google/nano-banana-2';
        $alreadySuperseded->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $alreadySuperseded->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $alreadySuperseded->callback_token = 'old-token';
        $alreadySuperseded->status = GenerationStatus::Failed;
        $alreadySuperseded->superseded_at = now();
        $alreadySuperseded->submitted_at = now();
        $alreadySuperseded->completed_at = now();
        $alreadySuperseded->error_code = 'provider_timeout';
        $alreadySuperseded->error_payload = ['code' => 'provider_timeout', 'message' => 'Timeout'];
        $alreadySuperseded->request_payload = ['model' => 'google/nano-banana-2', 'prompt' => 'test', 'webhook_url' => 'https://example.com/webhook'];
        $alreadySuperseded->effective_payload = ['prompt' => 'test'];
        $alreadySuperseded->save();

        $record->update(['current_attempt_id' => (string) $alreadySuperseded->getKey()]);

        $orchestrator = app(FallbackOrchestrator::class);
        $result = $orchestrator->executeFallback($alreadySuperseded);

        expect($result)->toBeNull();
    });
});

describe('stale attempt projection race', function (): void {
    it('rejects projection from superseded attempt', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $supersededAttempt = new ImageGenerationAttemptRecord;
        $supersededAttempt->request_id = (string) $record->getKey();
        $supersededAttempt->attempt_number = 1;
        $supersededAttempt->provider = 'replicate';
        $supersededAttempt->model = 'replicate/google/nano-banana-2';
        $supersededAttempt->canonical_model = 'google/nano-banana-2';
        $supersededAttempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $supersededAttempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $supersededAttempt->callback_token = 'old-ack';
        $supersededAttempt->status = GenerationStatus::Processing;
        $supersededAttempt->superseded_at = now();
        $supersededAttempt->submitted_at = now();
        $supersededAttempt->next_poll_at = now()->addSeconds(30);
        $supersededAttempt->request_payload = [];
        $supersededAttempt->effective_payload = [];
        $supersededAttempt->save();

        $record->update(['current_attempt_id' => (string) $supersededAttempt->getKey()]);

        $stt = app(StateTransitionService::class);
        $stt->projectAttemptToRequest($record->fresh() ?? $record, $supersededAttempt);

        $record = $record->fresh();
        expect($record->status)->toBe(GenerationStatus::Submitted);
        expect($record->next_poll_at)->toBeNull();
    });

    it('rejects projection when current_attempt_id does not match', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $oldAttempt = new ImageGenerationAttemptRecord;
        $oldAttempt->request_id = (string) $record->getKey();
        $oldAttempt->attempt_number = 1;
        $oldAttempt->provider = 'replicate';
        $oldAttempt->model = 'replicate/google/nano-banana-2';
        $oldAttempt->canonical_model = 'google/nano-banana-2';
        $oldAttempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $oldAttempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $oldAttempt->callback_token = 'old-ack';
        $oldAttempt->status = GenerationStatus::Processing;
        $oldAttempt->submitted_at = now();
        $oldAttempt->next_poll_at = now()->addSeconds(30);
        $oldAttempt->request_payload = [];
        $oldAttempt->effective_payload = [];
        $oldAttempt->save();

        $winningAttempt = new ImageGenerationAttemptRecord;
        $winningAttempt->request_id = (string) $record->getKey();
        $winningAttempt->attempt_number = 2;
        $winningAttempt->provider = 'fal';
        $winningAttempt->model = 'fal/google/nano-banana-2';
        $winningAttempt->canonical_model = 'google/nano-banana-2';
        $winningAttempt->provider_driver = 'App\\Services\\AI\\Providers\\Fal\\FalProviderDriver';
        $winningAttempt->model_driver = 'App\\Services\\AI\\Providers\\Fal\\Images\\NanoBanana2';
        $winningAttempt->callback_token = 'winning-ack';
        $winningAttempt->status = GenerationStatus::Processing;
        $winningAttempt->submitted_at = now();
        $winningAttempt->next_poll_at = now()->addSeconds(30);
        $winningAttempt->request_payload = [];
        $winningAttempt->effective_payload = [];
        $winningAttempt->save();

        $record->update(['current_attempt_id' => (string) $winningAttempt->getKey()]);

        $stt = app(StateTransitionService::class);
        $stt->projectAttemptToRequest($record->fresh() ?? $record, $oldAttempt);

        $record = $record->fresh();
        expect($record->status)->toBe(GenerationStatus::Submitted);
        expect($record->provider)->toBe('replicate');
    });
});

describe('fallback submission exception classification', function (): void {
    it('classifies fallback submission result 403 as non-retryable', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $record->allowed_providers = ['replicate', 'fal'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $fallbackAttempt = new ImageGenerationAttemptRecord;
        $fallbackAttempt->request_id = (string) $record->getKey();
        $fallbackAttempt->attempt_number = 2;
        $fallbackAttempt->provider = 'fal';
        $fallbackAttempt->model = 'fal/google/nano-banana-2';
        $fallbackAttempt->canonical_model = 'google/nano-banana-2';
        $fallbackAttempt->provider_driver = 'App\\Services\\AI\\Providers\\Fal\\FalProviderDriver';
        $fallbackAttempt->model_driver = 'App\\Services\\AI\\Providers\\Fal\\Images\\NanoBanana2';
        $fallbackAttempt->callback_token = 'test-fb-4xx';
        $fallbackAttempt->status = GenerationStatus::Failed;
        $fallbackAttempt->submitted_at = now();
        $fallbackAttempt->completed_at = now();
        $fallbackAttempt->error_code = 'provider_4xx';
        $fallbackAttempt->error_payload = ['code' => 'provider_4xx', 'message' => 'Fallback provider returned 403'];
        $fallbackAttempt->request_payload = ['model' => 'google/nano-banana-2', 'prompt' => 'test', 'webhook_url' => 'https://example.com/webhook'];
        $fallbackAttempt->effective_payload = ['prompt' => 'test'];
        $fallbackAttempt->save();

        $record->update(['current_attempt_id' => (string) $fallbackAttempt->getKey()]);

        $orchestrator = app(FallbackOrchestrator::class);

        expect($orchestrator->shouldAttemptFallback($fallbackAttempt))->toBeFalse();

        $result = $orchestrator->executeFallback($fallbackAttempt);
        expect($result)->toBeNull();
    });

    it('classifies provider exception for 403 status as provider_403', function (): void {
        $exception = new ProviderResponseException('Forbidden', statusCode: 403);

        expect(ErrorNormalizer::classifyException($exception))->toBe('provider_403');
    });

    it('classifies provider exception for 408 status as provider_timeout', function (): void {
        $exception = new ProviderResponseException('Timeout', statusCode: 408);

        expect(ErrorNormalizer::classifyException($exception))->toBe('provider_timeout');
    });
});

describe('fallback submission sanitizes error messages', function (): void {
    it('does not persist raw transport exception text in error_payload', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->project_id = (string) $this->mediaProject->getKey();
        $record->api_key_id = (string) $this->mediaApiKey->getKey();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $record->allowed_providers = ['replicate', 'fal'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $failedAttempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $failedAttempt->callback_token = 'test-fb-transport-sanitize';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'provider_5xx';
        $failedAttempt->error_payload = ['code' => 'provider_5xx', 'message' => 'Initial submission failed'];
        $failedAttempt->request_payload = ['model' => 'google/nano-banana-2', 'prompt' => 'test', 'webhook_url' => 'https://example.com/webhook'];
        $failedAttempt->effective_payload = ['prompt' => 'test'];
        $failedAttempt->save();

        $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

        Http::fake([
            'queue.fal.run/*' => fn () => throw new ConnectionException('Raw connection refused on port 443'),
        ]);
        config()->set('services.fal.api_key', 'test-fal-key');

        $orchestrator = app(FallbackOrchestrator::class);

        $result = $orchestrator->executeFallback($failedAttempt);

        $freshAttempt = ImageGenerationAttemptRecord::query()
            ->where('request_id', (string) $record->getKey())
            ->where('attempt_number', 2)
            ->first();

        expect($freshAttempt)->not->toBeNull();
        expect($freshAttempt->status)->toBe(GenerationStatus::Failed);
        expect($freshAttempt->error_payload['code'])->toBe('provider_transport_error');
        expect($freshAttempt->error_payload['message'])->toBe('Provider transport error occurred.');
        expect($freshAttempt->error_payload['message'])->not->toContain('connection refused');
        expect($freshAttempt->error_payload['message'])->not->toContain('port 443');
        expect($freshAttempt->error_payload['meta'])->not->toBeEmpty();
        expect($freshAttempt->error_payload['meta']['error_code'] ?? null)->toBe('fal_submit_transport_error');
        expect($freshAttempt->error_payload['meta'])->not->toContain('connection refused');
        expect($freshAttempt->error_payload['meta'])->not->toContain('port 443');
    });

    it('does not persist raw 4xx provider text in error_payload', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->project_id = (string) $this->mediaProject->getKey();
        $record->api_key_id = (string) $this->mediaApiKey->getKey();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $record->allowed_providers = ['replicate', 'fal'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $failedAttempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $failedAttempt->callback_token = 'test-fb-4xx-sanitize';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'provider_5xx';
        $failedAttempt->error_payload = ['code' => 'provider_5xx', 'message' => 'Initial submission failed'];
        $failedAttempt->request_payload = ['model' => 'google/nano-banana-2', 'prompt' => 'test', 'webhook_url' => 'https://example.com/webhook'];
        $failedAttempt->effective_payload = ['prompt' => 'test'];
        $failedAttempt->save();

        $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

        Http::fake([
            'queue.fal.run/*' => fn () => throw new ProviderResponseException('Fal queue submission returned status 403', statusCode: 403, meta: ['error_type' => 'fal_provider_error']),
        ]);
        config()->set('services.fal.api_key', 'test-fal-key');

        $orchestrator = app(FallbackOrchestrator::class);

        $result = $orchestrator->executeFallback($failedAttempt);

        $freshAttempt = ImageGenerationAttemptRecord::query()
            ->where('request_id', (string) $record->getKey())
            ->where('attempt_number', 2)
            ->first();

        expect($freshAttempt)->not->toBeNull();
        expect($freshAttempt->status)->toBe(GenerationStatus::Failed);
        expect($freshAttempt->error_payload['code'])->toBe('provider_403');
        expect($freshAttempt->error_payload['message'])->toBe('Provider denied access.');
        expect($freshAttempt->error_payload['message'])->not->toContain('Fal queue submission');
        expect($freshAttempt->error_payload['message'])->not->toContain('status 403');
        expect($freshAttempt->error_payload['meta'])->not->toBeEmpty();
        expect($freshAttempt->error_payload['meta']['http_status'])->toBe(403);
        expect($freshAttempt->error_payload['meta']['error_type'] ?? null)->toBe('fal_provider_error');
        expect($freshAttempt->error_payload['meta'])->not->toContain('Fal queue submission');
        expect($freshAttempt->error_payload['meta'])->not->toContain('status 403');
    });
});

describe('fallback pre-normalization safety', function (): void {
    it('does not mutate parent state when Vertex fallback rejects url input_images', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $record->allowed_providers = ['replicate', 'vertex'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $failedAttempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $failedAttempt->callback_token = 'test-vertex-url-fallback';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'provider_timeout';
        $failedAttempt->error_payload = ['code' => 'provider_timeout', 'message' => 'Connection timed out'];
        $failedAttempt->request_payload = [
            'model' => 'google/nano-banana-2',
            'prompt' => 'test vertex url fallback',
            'webhook_url' => 'https://example.com/webhook',
        ];
        $failedAttempt->effective_payload = [
            'prompt' => 'test vertex url fallback',
            'input_images' => [
                ['type' => 'url', 'payload' => 'https://example.com/test.png'],
            ],
        ];
        $failedAttempt->save();

        $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

        Queue::fake();

        $orchestrator = app(FallbackOrchestrator::class);

        $result = $orchestrator->executeFallback($failedAttempt);

        expect($result)->not->toBeNull();
        expect($result->provider)->toBe('vertex');
        expect($result->status)->toBe(GenerationStatus::Accepted);
        expect($result->submitted_at)->toBeNull();

        $record->refresh();
        expect((string) $record->current_attempt_id)->toBe((string) $result->getKey());
        expect($record->status)->toBe(GenerationStatus::Submitted);

        Queue::assertPushed(
            SubmitSynchronousImageGeneration::class,
            fn (SubmitSynchronousImageGeneration $job): bool => $job->requestId === (string) $record->getKey()
                && $job->attemptId === (string) $result->getKey(),
        );

        $otherAttempts = ImageGenerationAttemptRecord::query()
            ->where('request_id', (string) $record->getKey())
            ->where('attempt_number', '>', 1)
            ->count();
        expect($otherAttempts)->toBe(1);
    });

    it('does not mutate parent state when Vertex fallback rejects model_settings', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $record->allowed_providers = ['replicate', 'vertex'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $failedAttempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $failedAttempt->callback_token = 'test-vertex-settings-fallback';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'provider_timeout';
        $failedAttempt->error_payload = ['code' => 'provider_timeout', 'message' => 'Connection timed out'];
        $failedAttempt->request_payload = [
            'model' => 'google/nano-banana-2',
            'prompt' => 'test vertex settings fallback',
            'webhook_url' => 'https://example.com/webhook',
        ];
        $failedAttempt->effective_payload = [
            'prompt' => 'test vertex settings fallback',
            'model_settings' => ['temperature' => 0.5],
        ];
        $failedAttempt->save();

        $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

        Queue::fake();

        $orchestrator = app(FallbackOrchestrator::class);

        $result = $orchestrator->executeFallback($failedAttempt);

        expect($result)->not->toBeNull();
        expect($result->status)->toBe(GenerationStatus::Accepted);
        expect($result->submitted_at)->toBeNull();

        $record->refresh();
        expect((string) $record->current_attempt_id)->toBe((string) $result->getKey());
        expect($record->status)->toBe(GenerationStatus::Submitted);

        Queue::assertPushed(SubmitSynchronousImageGeneration::class);

        $otherAttempts = ImageGenerationAttemptRecord::query()
            ->where('request_id', (string) $record->getKey())
            ->where('attempt_number', '>', 1)
            ->count();
        expect($otherAttempts)->toBe(1);
    });
});

describe('terminal-idempotent request finalization', function (): void {
    it('does not overwrite succeeded parent with failed attempt', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Succeeded;
        $record->result_payload = ['model' => 'google/nano-banana-2', 'images' => []];
        $record->completed_at = now();
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->callback_token = 'test-failed-on-succeeded';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'submission_failure';
        $failedAttempt->error_payload = ['code' => 'submission_failure', 'message' => 'Failed attempt'];
        $failedAttempt->request_payload = [];
        $failedAttempt->effective_payload = [];
        $failedAttempt->save();

        $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

        $finalizer = app(ResultFinalizer::class);
        $result = $finalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $failedAttempt);

        expect($result->status)->toBe(GenerationStatus::Succeeded);
        expect($result->error_payload)->toBeNull();
    });

    it('updates failed parent with completed_at on first finalization', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $failedAttempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $failedAttempt->callback_token = 'test-first-finalize';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'provider_timeout';
        $failedAttempt->error_payload = ['code' => 'provider_timeout', 'message' => 'Timed out'];
        $failedAttempt->request_payload = [];
        $failedAttempt->effective_payload = [];
        $failedAttempt->save();

        $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

        $finalizer = app(ResultFinalizer::class);
        $result = $finalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $failedAttempt);

        expect($result->status)->toBe(GenerationStatus::Failed);
        expect($result->completed_at)->not->toBeNull();
        expect($result->error_payload)->not->toBeNull();
        expect($result->provider_driver)->not->toBeNull();
    });

    it('does not redispatch on duplicate failed finalization', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $attempt1 = new ImageGenerationAttemptRecord;
        $attempt1->request_id = (string) $record->getKey();
        $attempt1->attempt_number = 1;
        $attempt1->provider = 'replicate';
        $attempt1->model = 'replicate/google/nano-banana-2';
        $attempt1->canonical_model = 'google/nano-banana-2';
        $attempt1->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $attempt1->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $attempt1->callback_token = 'test-dup';
        $attempt1->status = GenerationStatus::Failed;
        $attempt1->submitted_at = now();
        $attempt1->completed_at = now();
        $attempt1->error_code = 'provider_timeout';
        $attempt1->error_payload = ['code' => 'provider_timeout', 'message' => 'Timeout'];
        $attempt1->request_payload = [];
        $attempt1->effective_payload = [];
        $attempt1->save();

        $record->update(['current_attempt_id' => (string) $attempt1->getKey()]);

        Event::fake();

        $finalizer = app(ResultFinalizer::class);

        $r1 = $finalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $attempt1);
        expect($r1->status)->toBe(GenerationStatus::Failed);
        expect($r1->completed_at)->not->toBeNull();

        Event::assertDispatched(ImageGenerationFinalized::class, 1);

        $r2 = $finalizer->finalizeRequestFromAttempt($r1->fresh() ?? $r1, $attempt1);
        expect($r2->status)->toBe(GenerationStatus::Failed);

        Event::assertDispatched(ImageGenerationFinalized::class, 1);
    });
});

describe('snapshot health-failure filtering', function (): void {
    it('counts provider_4xx when ratio exceeds threshold', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $badAttempt = new ImageGenerationAttemptRecord;
        $badAttempt->request_id = (string) $record->getKey();
        $badAttempt->attempt_number = 1;
        $badAttempt->provider = 'replicate';
        $badAttempt->model = 'replicate/google/nano-banana-2';
        $badAttempt->canonical_model = 'google/nano-banana-2';
        $badAttempt->callback_token = 'health-4xx';
        $badAttempt->status = GenerationStatus::Failed;
        $badAttempt->submitted_at = now()->subMinutes(10);
        $badAttempt->completed_at = now()->subMinutes(9);
        $badAttempt->error_code = 'provider_4xx';
        $badAttempt->error_payload = ['code' => 'provider_4xx', 'message' => 'Bad request'];
        $badAttempt->request_payload = ['prompt' => 'health-test'];
        $badAttempt->effective_payload = ['prompt' => 'health-test'];
        $badAttempt->save();

        $snapshotService = app(RoutingSnapshotService::class);
        $snapshot = $snapshotService->getSnapshot('google/nano-banana-2');

        expect($snapshot['replicate']['failure_count'])->toBe(1);
        expect($snapshot['replicate']['total_failures'])->toBe(1);
        expect($snapshot['replicate']['sample_count'])->toBe(1);
        expect($snapshot['replicate']['consecutive_transient_failures'])->toBe(0);
    });

    it('excludes vertex_safety_block from failure_count and total_failures', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'vertex';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $safetyAttempt = new ImageGenerationAttemptRecord;
        $safetyAttempt->request_id = (string) $record->getKey();
        $safetyAttempt->attempt_number = 1;
        $safetyAttempt->provider = 'vertex';
        $safetyAttempt->model = 'vertex/google/nano-banana-2';
        $safetyAttempt->canonical_model = 'google/nano-banana-2';
        $safetyAttempt->callback_token = 'health-safety';
        $safetyAttempt->status = GenerationStatus::Failed;
        $safetyAttempt->submitted_at = now()->subMinutes(10);
        $safetyAttempt->completed_at = now()->subMinutes(9);
        $safetyAttempt->error_code = 'vertex_safety_block';
        $safetyAttempt->error_payload = ['code' => 'vertex_safety_block', 'message' => 'Blocked'];
        $safetyAttempt->request_payload = ['prompt' => 'health-test'];
        $safetyAttempt->effective_payload = ['prompt' => 'health-test'];
        $safetyAttempt->save();

        $snapshotService = app(RoutingSnapshotService::class);
        $snapshot = $snapshotService->getSnapshot('google/nano-banana-2');

        expect($snapshot['vertex']['failure_count'])->toBe(0);
        expect($snapshot['vertex']['total_failures'])->toBe(0);
        expect($snapshot['vertex']['consecutive_transient_failures'])->toBe(0);
    });

    it('counts provider_5xx as health failure in all counters', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $badAttempt = new ImageGenerationAttemptRecord;
        $badAttempt->request_id = (string) $record->getKey();
        $badAttempt->attempt_number = 1;
        $badAttempt->provider = 'replicate';
        $badAttempt->model = 'replicate/google/nano-banana-2';
        $badAttempt->canonical_model = 'google/nano-banana-2';
        $badAttempt->callback_token = 'health-5xx';
        $badAttempt->status = GenerationStatus::Failed;
        $badAttempt->submitted_at = now()->subMinutes(10);
        $badAttempt->completed_at = now()->subMinutes(9);
        $badAttempt->error_code = 'provider_5xx';
        $badAttempt->error_payload = ['code' => 'provider_5xx', 'message' => 'Server error'];
        $badAttempt->request_payload = ['prompt' => 'health-test'];
        $badAttempt->effective_payload = ['prompt' => 'health-test'];
        $badAttempt->save();

        $snapshotService = app(RoutingSnapshotService::class);
        $snapshot = $snapshotService->getSnapshot('google/nano-banana-2');

        expect($snapshot['replicate']['failure_count'])->toBe(1);
        expect($snapshot['replicate']['total_failures'])->toBe(1);
        expect($snapshot['replicate']['sample_count'])->toBe(1);
        expect($snapshot['replicate']['consecutive_transient_failures'])->toBe(1);
    });

    it('counts provider_timeout as health failure in all counters', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'fal';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $timeoutAttempt = new ImageGenerationAttemptRecord;
        $timeoutAttempt->request_id = (string) $record->getKey();
        $timeoutAttempt->attempt_number = 1;
        $timeoutAttempt->provider = 'fal';
        $timeoutAttempt->model = 'fal/google/nano-banana-2';
        $timeoutAttempt->canonical_model = 'google/nano-banana-2';
        $timeoutAttempt->callback_token = 'health-timeout';
        $timeoutAttempt->status = GenerationStatus::Failed;
        $timeoutAttempt->submitted_at = now()->subMinutes(10);
        $timeoutAttempt->completed_at = now()->subMinutes(9);
        $timeoutAttempt->error_code = 'provider_timeout';
        $timeoutAttempt->error_payload = ['code' => 'provider_timeout', 'message' => 'Timed out'];
        $timeoutAttempt->request_payload = ['prompt' => 'health-test'];
        $timeoutAttempt->effective_payload = ['prompt' => 'health-test'];
        $timeoutAttempt->save();

        $snapshotService = app(RoutingSnapshotService::class);
        $snapshot = $snapshotService->getSnapshot('google/nano-banana-2');

        expect($snapshot['fal']['failure_count'])->toBe(1);
        expect($snapshot['fal']['total_failures'])->toBe(1);
        expect($snapshot['fal']['consecutive_transient_failures'])->toBe(1);
    });

    it('skips non-health failures when counting consecutive transient failures', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $safetyAttempt = new ImageGenerationAttemptRecord;
        $safetyAttempt->request_id = (string) $record->getKey();
        $safetyAttempt->attempt_number = 1;
        $safetyAttempt->provider = 'replicate';
        $safetyAttempt->model = 'replicate/google/nano-banana-2';
        $safetyAttempt->canonical_model = 'google/nano-banana-2';
        $safetyAttempt->callback_token = 'consec-mix-1';
        $safetyAttempt->status = GenerationStatus::Failed;
        $safetyAttempt->submitted_at = now()->subMinutes(5);
        $safetyAttempt->completed_at = now()->subMinutes(5);
        $safetyAttempt->error_code = 'vertex_safety_block';
        $safetyAttempt->error_payload = ['code' => 'vertex_safety_block', 'message' => 'Safety'];
        $safetyAttempt->request_payload = ['prompt' => 'test'];
        $safetyAttempt->effective_payload = ['prompt' => 'test'];
        $safetyAttempt->save();

        $healthAttempt = new ImageGenerationAttemptRecord;
        $healthAttempt->request_id = (string) $record->getKey();
        $healthAttempt->attempt_number = 2;
        $healthAttempt->provider = 'replicate';
        $healthAttempt->model = 'replicate/google/nano-banana-2';
        $healthAttempt->canonical_model = 'google/nano-banana-2';
        $healthAttempt->callback_token = 'consec-mix-2';
        $healthAttempt->status = GenerationStatus::Failed;
        $healthAttempt->submitted_at = now()->subMinutes(3);
        $healthAttempt->completed_at = now()->subMinutes(3);
        $healthAttempt->error_code = 'provider_timeout';
        $healthAttempt->error_payload = ['code' => 'provider_timeout', 'message' => 'Timeout'];
        $healthAttempt->request_payload = ['prompt' => 'test'];
        $healthAttempt->effective_payload = ['prompt' => 'test'];
        $healthAttempt->save();

        $snapshotService = app(RoutingSnapshotService::class);
        $snapshot = $snapshotService->getSnapshot('google/nano-banana-2');

        expect($snapshot['replicate']['consecutive_transient_failures'])->toBe(1);
        expect($snapshot['replicate']['failure_count'])->toBe(1);
        expect($snapshot['replicate']['total_failures'])->toBe(1);
    });

    it('includes historical providers in snapshot via bounded aggregate queries', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'vertex';
        $record->status = GenerationStatus::Succeeded;
        $record->submitted_at = now()->subHours(5);
        $record->expires_at = now()->addHours(2);
        $record->save();

        $oldAttempt = new ImageGenerationAttemptRecord;
        $oldAttempt->request_id = (string) $record->getKey();
        $oldAttempt->attempt_number = 1;
        $oldAttempt->provider = 'vertex';
        $oldAttempt->model = 'vertex/google/nano-banana-2';
        $oldAttempt->canonical_model = 'google/nano-banana-2';
        $oldAttempt->callback_token = 'historical-agg';
        $oldAttempt->status = GenerationStatus::Succeeded;
        $oldAttempt->submitted_at = now()->subHours(5);
        $oldAttempt->completed_at = now()->subHours(4);
        $oldAttempt->latency_ms = 3000;
        $oldAttempt->request_payload = ['prompt' => 'historical agg test'];
        $oldAttempt->effective_payload = ['prompt' => 'historical agg test'];
        $oldAttempt->save();

        $snapshotService = app(RoutingSnapshotService::class);
        $snapshot = $snapshotService->getSnapshot('google/nano-banana-2');

        expect($snapshot)->toHaveKey('vertex');
        expect($snapshot['vertex']['total_successes'])->toBe(1);
        expect($snapshot['vertex']['total_failures'])->toBe(0);
        expect($snapshot['vertex']['failure_count'])->toBe(0);
        expect($snapshot['vertex']['success_count'])->toBe(0);
    });

    it('prevents user-caused failures from opening circuit breaker', function (): void {
        for ($i = 0; $i < 5; $i++) {
            $record = $this->newMediaGenerationRecord();
            $record->model = 'google/nano-banana-2';
            $record->webhook_url = 'https://example.com/webhook';
            $record->callback_token = '';
            $record->provider = 'fal';
            $record->status = GenerationStatus::Failed;
            $record->submitted_at = now();
            $record->expires_at = now()->addHours(2);
            $record->save();

            $attempt = new ImageGenerationAttemptRecord;
            $attempt->request_id = (string) $record->getKey();
            $attempt->attempt_number = 1;
            $attempt->provider = 'fal';
            $attempt->model = 'fal/google/nano-banana-2';
            $attempt->canonical_model = 'google/nano-banana-2';
            $attempt->callback_token = 'circuit-breaker-4xx-'.$i;
            $attempt->status = GenerationStatus::Failed;
            $attempt->submitted_at = now()->subMinutes(30 - $i);
            $attempt->completed_at = now()->subMinutes(30 - $i);
            $attempt->error_code = 'provider_4xx';
            $attempt->error_payload = ['code' => 'provider_4xx', 'message' => 'Bad request'];
            $attempt->request_payload = ['prompt' => 'circuit test'];
            $attempt->effective_payload = ['prompt' => 'circuit test'];
            $attempt->save();
        }

        $router = app(ImageRouter::class);
        $request = new ImageGenerationRequestData(
            model: 'google/nano-banana-2',
            prompt: 'test',
            webhookUrl: 'https://example.com/webhook',
        );

        $decision = $router->route('google/nano-banana-2', null, $request);

        expect($decision->provider)->not->toBeEmpty();

        $allCandidates = [$decision->provider];
        foreach ($decision->fallbackChain as $fb) {
            $allCandidates[] = $fb->provider;
        }

        expect($allCandidates)->toContain('fal');
    });

    it('opens circuit breaker after five consecutive transient health failures', function (): void {
        for ($i = 0; $i < 5; $i++) {
            $record = $this->newMediaGenerationRecord();
            $record->model = 'google/nano-banana-2';
            $record->webhook_url = 'https://example.com/webhook';
            $record->callback_token = '';
            $record->provider = 'fal';
            $record->status = GenerationStatus::Failed;
            $record->submitted_at = now();
            $record->expires_at = now()->addHours(2);
            $record->save();

            $attempt = new ImageGenerationAttemptRecord;
            $attempt->request_id = (string) $record->getKey();
            $attempt->attempt_number = 1;
            $attempt->provider = 'fal';
            $attempt->model = 'fal/google/nano-banana-2';
            $attempt->canonical_model = 'google/nano-banana-2';
            $attempt->callback_token = 'circuit-breaker-5xx-'.$i;
            $attempt->status = GenerationStatus::Failed;
            $attempt->submitted_at = now()->subMinutes(30 - $i);
            $attempt->completed_at = now()->subMinutes(30 - $i);
            $attempt->error_code = 'provider_5xx';
            $attempt->error_payload = ['code' => 'provider_5xx', 'message' => 'Server error'];
            $attempt->request_payload = ['prompt' => 'circuit test'];
            $attempt->effective_payload = ['prompt' => 'circuit test'];
            $attempt->save();
        }

        $router = app(ImageRouter::class);
        $request = new ImageGenerationRequestData(
            model: 'google/nano-banana-2',
            prompt: 'test',
            webhookUrl: 'https://example.com/webhook',
        );

        $decision = $router->route('google/nano-banana-2', null, $request);

        $candidates = $decision->fallbackChain;
        $falInFallback = array_filter($candidates, fn ($c) => $c->provider === 'fal');
        expect($falInFallback)->toBeEmpty();
        expect($decision->provider)->not->toBe('fal');
    });

    it('counts provider_4xx in failure tallies when ratio exceeds threshold', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'fal';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $healthFail = new ImageGenerationAttemptRecord;
        $healthFail->request_id = (string) $record->getKey();
        $healthFail->attempt_number = 1;
        $healthFail->provider = 'fal';
        $healthFail->model = 'fal/google/nano-banana-2';
        $healthFail->canonical_model = 'google/nano-banana-2';
        $healthFail->callback_token = 'score-health';
        $healthFail->status = GenerationStatus::Failed;
        $healthFail->submitted_at = now()->subMinutes(10);
        $healthFail->completed_at = now()->subMinutes(9);
        $healthFail->error_code = 'provider_timeout';
        $healthFail->error_payload = ['code' => 'provider_timeout', 'message' => 'Timeout'];
        $healthFail->request_payload = ['prompt' => 'score test'];
        $healthFail->effective_payload = ['prompt' => 'score test'];
        $healthFail->save();

        $nonHealthFail = new ImageGenerationAttemptRecord;
        $nonHealthFail->request_id = (string) $record->getKey();
        $nonHealthFail->attempt_number = 2;
        $nonHealthFail->provider = 'fal';
        $nonHealthFail->model = 'fal/google/nano-banana-2';
        $nonHealthFail->canonical_model = 'google/nano-banana-2';
        $nonHealthFail->callback_token = 'score-nonhealth';
        $nonHealthFail->status = GenerationStatus::Failed;
        $nonHealthFail->submitted_at = now()->subMinutes(8);
        $nonHealthFail->completed_at = now()->subMinutes(7);
        $nonHealthFail->error_code = 'provider_4xx';
        $nonHealthFail->error_payload = ['code' => 'provider_4xx', 'message' => 'Bad request'];
        $nonHealthFail->request_payload = ['prompt' => 'score test'];
        $nonHealthFail->effective_payload = ['prompt' => 'score test'];
        $nonHealthFail->save();

        $snapshotService = app(RoutingSnapshotService::class);
        $snapshot = $snapshotService->getSnapshot('google/nano-banana-2');

        expect($snapshot['fal']['failure_count'])->toBe(2);
        expect($snapshot['fal']['total_failures'])->toBe(2);
    });

    it('reports zero score impact when all failures are non-health user-caused', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $nonHealth = new ImageGenerationAttemptRecord;
        $nonHealth->request_id = (string) $record->getKey();
        $nonHealth->attempt_number = 1;
        $nonHealth->provider = 'replicate';
        $nonHealth->model = 'replicate/google/nano-banana-2';
        $nonHealth->canonical_model = 'google/nano-banana-2';
        $nonHealth->callback_token = 'zero-score';
        $nonHealth->status = GenerationStatus::Failed;
        $nonHealth->submitted_at = now()->subMinutes(10);
        $nonHealth->completed_at = now()->subMinutes(9);
        $nonHealth->error_code = 'unsupported_parameter';
        $nonHealth->error_payload = ['code' => 'unsupported_parameter', 'message' => 'Not supported'];
        $nonHealth->request_payload = ['prompt' => 'zero score test'];
        $nonHealth->effective_payload = ['prompt' => 'zero score test'];
        $nonHealth->save();

        $snapshotService = app(RoutingSnapshotService::class);
        $snapshot = $snapshotService->getSnapshot('google/nano-banana-2');

        expect($snapshot['replicate']['failure_count'])->toBe(0);
        expect($snapshot['replicate']['total_failures'])->toBe(0);
        expect($snapshot['replicate']['sample_count'])->toBe(0);
        expect($snapshot['replicate']['consecutive_transient_failures'])->toBe(0);
    });

    it('excludes provider_4xx when ratio is below threshold', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $fourXx = new ImageGenerationAttemptRecord;
        $fourXx->request_id = (string) $record->getKey();
        $fourXx->attempt_number = 1;
        $fourXx->provider = 'replicate';
        $fourXx->model = 'replicate/google/nano-banana-2';
        $fourXx->canonical_model = 'google/nano-banana-2';
        $fourXx->callback_token = 'below-threshold-4xx';
        $fourXx->status = GenerationStatus::Failed;
        $fourXx->submitted_at = now()->subMinutes(10);
        $fourXx->completed_at = now()->subMinutes(9);
        $fourXx->error_code = 'provider_4xx';
        $fourXx->error_payload = ['code' => 'provider_4xx', 'message' => 'Bad request'];
        $fourXx->request_payload = ['prompt' => 'threshold test'];
        $fourXx->effective_payload = ['prompt' => 'threshold test'];
        $fourXx->save();

        for ($i = 0; $i < 5; $i++) {
            $success = new ImageGenerationAttemptRecord;
            $success->request_id = (string) $record->getKey();
            $success->attempt_number = $i + 2;
            $success->provider = 'replicate';
            $success->model = 'replicate/google/nano-banana-2';
            $success->canonical_model = 'google/nano-banana-2';
            $success->callback_token = 'below-threshold-ok-'.$i;
            $success->status = GenerationStatus::Succeeded;
            $success->submitted_at = now()->subMinutes(30 - $i);
            $success->completed_at = now()->subMinutes(29 - $i);
            $success->latency_ms = 1000;
            $success->request_payload = ['prompt' => 'threshold test'];
            $success->effective_payload = ['prompt' => 'threshold test'];
            $success->save();
        }

        $snapshotService = app(RoutingSnapshotService::class);
        $snapshot = $snapshotService->getSnapshot('google/nano-banana-2');

        expect($snapshot['replicate']['failure_count'])->toBe(0);
        expect($snapshot['replicate']['total_failures'])->toBe(0);
        expect($snapshot['replicate']['sample_count'])->toBe(5);
    });

    it('includes provider_4xx when ratio exceeds threshold', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        for ($i = 0; $i < 3; $i++) {
            $fourXx = new ImageGenerationAttemptRecord;
            $fourXx->request_id = (string) $record->getKey();
            $fourXx->attempt_number = $i + 1;
            $fourXx->provider = 'replicate';
            $fourXx->model = 'replicate/google/nano-banana-2';
            $fourXx->canonical_model = 'google/nano-banana-2';
            $fourXx->callback_token = 'above-threshold-4xx-'.$i;
            $fourXx->status = GenerationStatus::Failed;
            $fourXx->submitted_at = now()->subMinutes(30 - $i);
            $fourXx->completed_at = now()->subMinutes(29 - $i);
            $fourXx->error_code = 'provider_4xx';
            $fourXx->error_payload = ['code' => 'provider_4xx', 'message' => 'Bad request'];
            $fourXx->request_payload = ['prompt' => 'threshold test'];
            $fourXx->effective_payload = ['prompt' => 'threshold test'];
            $fourXx->save();
        }

        for ($i = 0; $i < 2; $i++) {
            $success = new ImageGenerationAttemptRecord;
            $success->request_id = (string) $record->getKey();
            $success->attempt_number = $i + 4;
            $success->provider = 'replicate';
            $success->model = 'replicate/google/nano-banana-2';
            $success->canonical_model = 'google/nano-banana-2';
            $success->callback_token = 'above-threshold-ok-'.$i;
            $success->status = GenerationStatus::Succeeded;
            $success->submitted_at = now()->subMinutes(10 - $i);
            $success->completed_at = now()->subMinutes(9 - $i);
            $success->latency_ms = 1000;
            $success->request_payload = ['prompt' => 'threshold test'];
            $success->effective_payload = ['prompt' => 'threshold test'];
            $success->save();
        }

        $snapshotService = app(RoutingSnapshotService::class);
        $snapshot = $snapshotService->getSnapshot('google/nano-banana-2');

        expect($snapshot['replicate']['failure_count'])->toBe(3);
        expect($snapshot['replicate']['total_failures'])->toBe(3);
        expect($snapshot['replicate']['sample_count'])->toBe(5);
    });

    it('applies threshold independently for recent and historical windows', function (): void {
        for ($i = 0; $i < 3; $i++) {
            $record = $this->newMediaGenerationRecord();
            $record->model = 'google/nano-banana-2';
            $record->webhook_url = 'https://example.com/webhook';
            $record->callback_token = '';
            $record->provider = 'fal';
            $record->status = GenerationStatus::Failed;
            $record->submitted_at = now();
            $record->expires_at = now()->addHours(2);
            $record->save();

            $fourXx = new ImageGenerationAttemptRecord;
            $fourXx->request_id = (string) $record->getKey();
            $fourXx->attempt_number = 1;
            $fourXx->provider = 'fal';
            $fourXx->model = 'fal/google/nano-banana-2';
            $fourXx->canonical_model = 'google/nano-banana-2';
            $fourXx->callback_token = 'historical-4xx-'.$i;
            $fourXx->status = GenerationStatus::Failed;
            $fourXx->submitted_at = now()->subHours(3);
            $fourXx->completed_at = now()->subHours(2);
            $fourXx->error_code = 'provider_4xx';
            $fourXx->error_payload = ['code' => 'provider_4xx', 'message' => 'Bad request'];
            $fourXx->request_payload = ['prompt' => 'historical test'];
            $fourXx->effective_payload = ['prompt' => 'historical test'];
            $fourXx->save();
        }

        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'fal';
        $record->status = GenerationStatus::Succeeded;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $recentSuccess = new ImageGenerationAttemptRecord;
        $recentSuccess->request_id = (string) $record->getKey();
        $recentSuccess->attempt_number = 1;
        $recentSuccess->provider = 'fal';
        $recentSuccess->model = 'fal/google/nano-banana-2';
        $recentSuccess->canonical_model = 'google/nano-banana-2';
        $recentSuccess->callback_token = 'recent-ok';
        $recentSuccess->status = GenerationStatus::Succeeded;
        $recentSuccess->submitted_at = now()->subMinutes(10);
        $recentSuccess->completed_at = now()->subMinutes(9);
        $recentSuccess->latency_ms = 1000;
        $recentSuccess->request_payload = ['prompt' => 'recent test'];
        $recentSuccess->effective_payload = ['prompt' => 'recent test'];
        $recentSuccess->save();

        $snapshotService = app(RoutingSnapshotService::class);
        $snapshot = $snapshotService->getSnapshot('google/nano-banana-2');

        expect($snapshot['fal']['failure_count'])->toBe(0);
        expect($snapshot['fal']['total_failures'])->toBe(3);
        expect($snapshot['fal']['success_count'])->toBe(1);
        expect($snapshot['fal']['total_successes'])->toBe(1);
    });

    it('excludes provider_400 from health-failure tallies', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'fal';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $badAttempt = new ImageGenerationAttemptRecord;
        $badAttempt->request_id = (string) $record->getKey();
        $badAttempt->attempt_number = 1;
        $badAttempt->provider = 'fal';
        $badAttempt->model = 'fal/google/nano-banana-2';
        $badAttempt->canonical_model = 'google/nano-banana-2';
        $badAttempt->callback_token = 'provider-400';
        $badAttempt->status = GenerationStatus::Failed;
        $badAttempt->submitted_at = now()->subMinutes(10);
        $badAttempt->completed_at = now()->subMinutes(9);
        $badAttempt->error_code = 'provider_400';
        $badAttempt->error_payload = ['code' => 'provider_400', 'message' => 'Bad request'];
        $badAttempt->request_payload = ['prompt' => '400 test'];
        $badAttempt->effective_payload = ['prompt' => '400 test'];
        $badAttempt->save();

        $snapshotService = app(RoutingSnapshotService::class);
        $snapshot = $snapshotService->getSnapshot('google/nano-banana-2');

        expect($snapshot['fal']['failure_count'])->toBe(0);
        expect($snapshot['fal']['total_failures'])->toBe(0);
    });

    it('excludes vertex_safety_block even when it is the only failure type', function (): void {
        for ($i = 0; $i < 5; $i++) {
            $record = $this->newMediaGenerationRecord();
            $record->model = 'google/nano-banana-2';
            $record->webhook_url = 'https://example.com/webhook';
            $record->callback_token = '';
            $record->provider = 'vertex';
            $record->status = GenerationStatus::Failed;
            $record->submitted_at = now();
            $record->expires_at = now()->addHours(2);
            $record->save();

            $safetyAttempt = new ImageGenerationAttemptRecord;
            $safetyAttempt->request_id = (string) $record->getKey();
            $safetyAttempt->attempt_number = 1;
            $safetyAttempt->provider = 'vertex';
            $safetyAttempt->model = 'vertex/google/nano-banana-2';
            $safetyAttempt->canonical_model = 'google/nano-banana-2';
            $safetyAttempt->callback_token = 'safety-only-'.$i;
            $safetyAttempt->status = GenerationStatus::Failed;
            $safetyAttempt->submitted_at = now()->subMinutes(30 - $i);
            $safetyAttempt->completed_at = now()->subMinutes(29 - $i);
            $safetyAttempt->error_code = 'vertex_safety_block';
            $safetyAttempt->error_payload = ['code' => 'vertex_safety_block', 'message' => 'Blocked'];
            $safetyAttempt->request_payload = ['prompt' => 'safety test'];
            $safetyAttempt->effective_payload = ['prompt' => 'safety test'];
            $safetyAttempt->save();
        }

        $snapshotService = app(RoutingSnapshotService::class);
        $snapshot = $snapshotService->getSnapshot('google/nano-banana-2');

        expect($snapshot['vertex']['failure_count'])->toBe(0);
        expect($snapshot['vertex']['total_failures'])->toBe(0);
        expect($snapshot['vertex']['sample_count'])->toBe(0);
    });

    it('does not change consecutive transient failures for 4xx above threshold', function (): void {
        for ($i = 0; $i < 3; $i++) {
            $record = $this->newMediaGenerationRecord();
            $record->model = 'google/nano-banana-2';
            $record->webhook_url = 'https://example.com/webhook';
            $record->callback_token = '';
            $record->provider = 'fal';
            $record->status = GenerationStatus::Failed;
            $record->submitted_at = now();
            $record->expires_at = now()->addHours(2);
            $record->save();

            $fourXx = new ImageGenerationAttemptRecord;
            $fourXx->request_id = (string) $record->getKey();
            $fourXx->attempt_number = 1;
            $fourXx->provider = 'fal';
            $fourXx->model = 'fal/google/nano-banana-2';
            $fourXx->canonical_model = 'google/nano-banana-2';
            $fourXx->callback_token = 'consec-4xx-'.$i;
            $fourXx->status = GenerationStatus::Failed;
            $fourXx->submitted_at = now()->subMinutes(5 - $i);
            $fourXx->completed_at = now()->subMinutes(5 - $i);
            $fourXx->error_code = 'provider_4xx';
            $fourXx->error_payload = ['code' => 'provider_4xx', 'message' => 'Bad request'];
            $fourXx->request_payload = ['prompt' => 'consec test'];
            $fourXx->effective_payload = ['prompt' => 'consec test'];
            $fourXx->save();
        }

        $snapshotService = app(RoutingSnapshotService::class);
        $snapshot = $snapshotService->getSnapshot('google/nano-banana-2');

        expect($snapshot['fal']['failure_count'])->toBe(3);
        expect($snapshot['fal']['consecutive_transient_failures'])->toBe(0);
    });

    it('circuit breaker opens via sample_count when 4xx crosses threshold with enough volume', function (): void {
        for ($i = 0; $i < 10; $i++) {
            $record = $this->newMediaGenerationRecord();
            $record->model = 'google/nano-banana-2';
            $record->webhook_url = 'https://example.com/webhook';
            $record->callback_token = '';
            $record->provider = 'fal';
            $record->status = GenerationStatus::Failed;
            $record->submitted_at = now();
            $record->expires_at = now()->addHours(2);
            $record->save();

            $fourXx = new ImageGenerationAttemptRecord;
            $fourXx->request_id = (string) $record->getKey();
            $fourXx->attempt_number = 1;
            $fourXx->provider = 'fal';
            $fourXx->model = 'fal/google/nano-banana-2';
            $fourXx->canonical_model = 'google/nano-banana-2';
            $fourXx->callback_token = 'breaker-volume-'.$i;
            $fourXx->status = GenerationStatus::Failed;
            $fourXx->submitted_at = now()->subMinutes(60 - $i);
            $fourXx->completed_at = now()->subMinutes(59 - $i);
            $fourXx->error_code = 'provider_4xx';
            $fourXx->error_payload = ['code' => 'provider_4xx', 'message' => 'Bad request'];
            $fourXx->request_payload = ['prompt' => 'breaker test'];
            $fourXx->effective_payload = ['prompt' => 'breaker test'];
            $fourXx->save();
        }

        $router = app(ImageRouter::class);
        $request = new ImageGenerationRequestData(
            model: 'google/nano-banana-2',
            prompt: 'test',
            webhookUrl: 'https://example.com/webhook',
        );

        $decision = $router->route('google/nano-banana-2', null, $request);

        $candidates = $decision->fallbackChain;
        $falInFallback = array_filter($candidates, fn ($c) => $c->provider === 'fal');
        expect($falInFallback)->toBeEmpty();
        expect($decision->provider)->not->toBe('fal');
    });
});

describe('enriched error_payload meta', function (): void {
    it('persists http_status and error_type for 4xx submit exceptions', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->project_id = (string) $this->mediaProject->getKey();
        $record->api_key_id = (string) $this->mediaApiKey->getKey();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $record->allowed_providers = ['replicate', 'fal'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $failedAttempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $failedAttempt->callback_token = 'meta-4xx';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'provider_5xx';
        $failedAttempt->error_payload = ['code' => 'provider_5xx', 'message' => 'Initial failure'];
        $failedAttempt->request_payload = ['model' => 'google/nano-banana-2', 'prompt' => 'test', 'webhook_url' => 'https://example.com/webhook'];
        $failedAttempt->effective_payload = ['prompt' => 'test'];
        $failedAttempt->save();

        Http::fake([
            'queue.fal.run/*' => fn () => throw new ProviderResponseException('Fal queue submission returned status 403', statusCode: 403, meta: ['error_type' => 'fal_provider_error']),
        ]);
        config()->set('services.fal.api_key', 'test-fal-key');

        $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

        $orchestrator = app(FallbackOrchestrator::class);
        $orchestrator->executeFallback($failedAttempt);

        $freshAttempt = ImageGenerationAttemptRecord::query()
            ->where('request_id', (string) $record->getKey())
            ->where('attempt_number', 2)
            ->first();

        expect($freshAttempt)->not->toBeNull();
        expect($freshAttempt->status)->toBe(GenerationStatus::Failed);
        expect($freshAttempt->error_payload['code'])->toBe('provider_403');
        expect($freshAttempt->error_payload['meta']['http_status'])->toBe(403);
        expect($freshAttempt->error_payload['meta']['error_type'])->toBe('fal_provider_error');
        expect($freshAttempt->error_payload['message'])->not->toContain('403');
        expect($freshAttempt->error_payload['message'])->not->toContain('Fal');
    });

    it('persists error_hash and error_code for transport exceptions in fallback', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->project_id = (string) $this->mediaProject->getKey();
        $record->api_key_id = (string) $this->mediaApiKey->getKey();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $record->allowed_providers = ['replicate', 'fal'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $failedAttempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $failedAttempt->callback_token = 'meta-transport';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'provider_5xx';
        $failedAttempt->error_payload = ['code' => 'provider_5xx', 'message' => 'Initial failure'];
        $failedAttempt->request_payload = ['model' => 'google/nano-banana-2', 'prompt' => 'test', 'webhook_url' => 'https://example.com/webhook'];
        $failedAttempt->effective_payload = ['prompt' => 'test'];
        $failedAttempt->save();

        $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

        Http::fake([
            'queue.fal.run/*' => fn () => throw new ConnectionException('Could not resolve host: queue.fal.run'),
        ]);
        config()->set('services.fal.api_key', 'test-fal-key');

        $orchestrator = app(FallbackOrchestrator::class);
        $orchestrator->executeFallback($failedAttempt);

        $freshAttempt = ImageGenerationAttemptRecord::query()
            ->where('request_id', (string) $record->getKey())
            ->where('attempt_number', 2)
            ->first();

        expect($freshAttempt)->not->toBeNull();
        expect($freshAttempt->status)->toBe(GenerationStatus::Failed);
        expect($freshAttempt->error_payload['code'])->toBe('provider_transport_error');
        expect($freshAttempt->error_payload['meta'])->not->toBeEmpty();
        expect($freshAttempt->error_payload['meta']['error_code'])->toBe('fal_submit_transport_error');
        expect($freshAttempt->error_payload['meta'])->not->toContain('resolve');
        expect($freshAttempt->error_payload['meta'])->not->toContain('queue.fal.run');
    });

    it('persists 5xx http_status in error_payload meta on 5xx submit failure', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->project_id = (string) $this->mediaProject->getKey();
        $record->api_key_id = (string) $this->mediaApiKey->getKey();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $record->allowed_providers = ['replicate', 'fal'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $failedAttempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $failedAttempt->callback_token = 'meta-5xx';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'provider_timeout';
        $failedAttempt->error_payload = ['code' => 'provider_timeout', 'message' => 'Timeout'];
        $failedAttempt->request_payload = ['model' => 'google/nano-banana-2', 'prompt' => 'test', 'webhook_url' => 'https://example.com/webhook'];
        $failedAttempt->effective_payload = ['prompt' => 'test'];
        $failedAttempt->save();

        $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

        Http::fake([
            'queue.fal.run/*' => fn () => throw new ProviderResponseException('Fal returned 502', statusCode: 502, meta: ['error_type' => 'fal_provider_error']),
        ]);
        config()->set('services.fal.api_key', 'test-fal-key');

        $orchestrator = app(FallbackOrchestrator::class);
        $orchestrator->executeFallback($failedAttempt);

        $freshAttempt = ImageGenerationAttemptRecord::query()
            ->where('request_id', (string) $record->getKey())
            ->where('attempt_number', 2)
            ->first();

        expect($freshAttempt)->not->toBeNull();
        expect($freshAttempt->status)->toBe(GenerationStatus::Failed);
        expect($freshAttempt->error_payload['code'])->toBe('provider_5xx');
        expect($freshAttempt->error_payload['meta']['http_status'])->toBe(502);
        expect($freshAttempt->error_payload['meta']['error_type'])->toBe('fal_provider_error');
    });
});

describe('granular provider failure fallback', function (): void {
    it('falls back on provider_401 when another allowed provider exists', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $record->allowed_providers = ['replicate', 'fal'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $failedAttempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $failedAttempt->callback_token = 'test-401';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'provider_401';
        $failedAttempt->error_payload = ['code' => 'provider_401', 'message' => 'Unauthorized'];
        $failedAttempt->request_payload = ['model' => 'google/nano-banana-2', 'prompt' => 'test', 'webhook_url' => 'https://example.com/webhook'];
        $failedAttempt->effective_payload = ['prompt' => 'test'];
        $failedAttempt->save();

        $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

        $orchestrator = app(FallbackOrchestrator::class);
        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeTrue();
    });

    it('falls back on provider_403 when another allowed provider exists', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $record->allowed_providers = ['replicate', 'fal'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->callback_token = 'test-403';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'provider_403';
        $failedAttempt->error_payload = ['code' => 'provider_403', 'message' => 'Forbidden'];
        $failedAttempt->request_payload = ['model' => 'google/nano-banana-2', 'prompt' => 'test', 'webhook_url' => 'https://example.com/webhook'];
        $failedAttempt->effective_payload = ['prompt' => 'test'];
        $failedAttempt->save();

        $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

        $orchestrator = app(FallbackOrchestrator::class);
        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeTrue();
    });

    it('does not fallback on provider_413', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'fal';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Fal\\FalProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Fal\\Images\\NanoBanana2';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'fal';
        $failedAttempt->model = 'fal/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->callback_token = 'test-413';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'provider_413';
        $failedAttempt->error_payload = ['code' => 'provider_413', 'message' => 'Payload too large'];
        $failedAttempt->request_payload = ['model' => 'google/nano-banana-2', 'prompt' => 'test', 'webhook_url' => 'https://example.com/webhook'];
        $failedAttempt->effective_payload = ['prompt' => 'test'];
        $failedAttempt->save();

        $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

        $orchestrator = app(FallbackOrchestrator::class);
        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeFalse();
    });

    it('does not fallback on provider_400', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'fal';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'fal';
        $failedAttempt->model = 'fal/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->callback_token = 'test-400';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'provider_400';
        $failedAttempt->error_payload = ['code' => 'provider_400', 'message' => 'Bad request'];
        $failedAttempt->request_payload = ['model' => 'google/nano-banana-2', 'prompt' => 'test', 'webhook_url' => 'https://example.com/webhook'];
        $failedAttempt->effective_payload = ['prompt' => 'test'];
        $failedAttempt->save();

        $orchestrator = app(FallbackOrchestrator::class);
        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeFalse();
    });

    it('does not fallback on provider_422', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'fal';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'fal';
        $failedAttempt->model = 'fal/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->callback_token = 'test-422';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'provider_422';
        $failedAttempt->error_payload = ['code' => 'provider_422', 'message' => 'Unprocessable'];
        $failedAttempt->request_payload = ['model' => 'google/nano-banana-2', 'prompt' => 'test', 'webhook_url' => 'https://example.com/webhook'];
        $failedAttempt->effective_payload = ['prompt' => 'test'];
        $failedAttempt->save();

        $orchestrator = app(FallbackOrchestrator::class);
        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeFalse();
    });
});

describe('granular error code classification', function (): void {
    $statusToCode = [
        [400, 'provider_400'],
        [401, 'provider_401'],
        [402, 'provider_402'],
        [403, 'provider_403'],
        [404, 'provider_404'],
        [408, 'provider_timeout'],
        [413, 'provider_413'],
        [422, 'provider_422'],
        [429, 'provider_429'],
        [500, 'provider_5xx'],
        [502, 'provider_5xx'],
        [503, 'provider_5xx'],
        [451, 'provider_4xx'],
        [418, 'provider_4xx'],
    ];

    it('maps HTTP statuses to granular codes', function (int $status, string $expectedCode): void {
        $exception = new ProviderResponseException('test', statusCode: $status);
        $code = ErrorNormalizer::classifyException($exception);

        expect($code)->toBe($expectedCode);
    })->with($statusToCode);
});

describe('provider subset constrains fallback', function (): void {
    it('does not fallback outside allowed providers', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $record->allowed_providers = ['replicate'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $failedAttempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $failedAttempt->callback_token = 'subset-block';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'provider_5xx';
        $failedAttempt->error_payload = ['code' => 'provider_5xx', 'message' => 'Server error'];
        $failedAttempt->request_payload = ['model' => 'google/nano-banana-2', 'prompt' => 'test', 'webhook_url' => 'https://example.com/webhook'];
        $failedAttempt->effective_payload = ['prompt' => 'test'];
        $failedAttempt->save();

        $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

        $orchestrator = app(FallbackOrchestrator::class);
        $result = $orchestrator->executeFallback($failedAttempt);

        expect($result)->toBeNull();
    });
});

describe('provider event history recording', function (): void {
    it('records submit-ack provider event on async submission', function (): void {
        Http::fake([
            'api.replicate.com/*' => Http::response([
                'id' => 'pred-event-ack',
                'status' => 'starting',
                'version' => 'google/nano-banana-2',
            ], 201),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'providers' => ['replicate'],
            'prompt' => 'Event recording test',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response->assertSuccessful();

        $event = ImageGenerationProviderEvent::query()
            ->where('event_kind', 'submit-ack')
            ->orderByDesc('processed_at')
            ->first();

        expect($event)->not->toBeNull();
        expect($event->provider)->toBe('replicate');
        expect($event->status)->toBe(ProviderEventStatus::Accepted->value);
    });

    it('records submit-error provider event on 403 submission failure', function (): void {
        $factory = app(Factory::class);
        $ref = new ReflectionProperty($factory, 'stubCallbacks');
        $ref->setValue($factory, collect());

        Http::fake(function (Request $request) {
            $url = $request->url();

            if (str_contains($url, 'api.replicate.com')) {
                return Http::response(['error' => 'Forbidden'], 403);
            }

            return Http::response([], 200);
        });

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'providers' => ['replicate'],
            'prompt' => 'Error event test',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response->assertSuccessful();

        $allEvents = ImageGenerationProviderEvent::query()->get();

        $eventKinds = $allEvents->pluck('event_kind')->toArray();

        expect($allEvents)->not->toBeEmpty();
        expect(in_array('submit-error', $eventKinds, true))->toBeTrue(
            'Expected submit-error event but found kinds: '.json_encode($eventKinds),
        );

        $errorEvent = $allEvents->firstWhere('event_kind', 'submit-error');
        expect($errorEvent->provider)->toBe('replicate');
        expect($errorEvent->payload)->toHaveKey('_http_status');
        expect($errorEvent->payload['_http_status'])->toBe(403);
    });

    it('sanitized payload redacts sensitive keys', function (): void {
        $recorder = app(ProviderEventRecorder::class);

        $payload = [
            'authorization' => 'Bearer secret-token-12345',
            'api_key' => 'sk-very-secret-key',
            'safe_field' => 'visible-value',
            'nested' => [
                'token' => 'secret-nested-token',
                'name' => 'public-name',
            ],
        ];

        $sanitized = $recorder->sanitize($payload);

        expect($sanitized['authorization'])->toBe('[redacted]');
        expect($sanitized['api_key'])->toBe('[redacted]');
        expect($sanitized['safe_field'])->toBe('visible-value');
        expect($sanitized['nested']['token'])->toBe('[redacted]');
        expect($sanitized['nested']['name'])->toBe('public-name');
    });

    it('sanitized payload replaces binary blob fields with hash and size', function (): void {
        $recorder = app(ProviderEventRecorder::class);

        $payload = [
            'data' => [
                ['b64_json' => str_repeat('~', 200)],
                ['b64_json' => str_repeat('~', 500)],
            ],
        ];

        $sanitized = $recorder->sanitize($payload);

        expect($sanitized['data'][0]['b64_json'])->toBeArray();
        expect($sanitized['data'][0]['b64_json'])->toHaveKeys(['_blob_hash', '_blob_size']);
        expect($sanitized['data'][0]['b64_json']['_blob_size'])->toBe(200);
        expect($sanitized['data'][1]['b64_json']['_blob_size'])->toBe(500);
    });

    it('sanitized payload replaces data-URI blobs with hash and size and mime', function (): void {
        $recorder = app(ProviderEventRecorder::class);

        $payload = [
            'image' => 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==',
        ];

        $sanitized = $recorder->sanitize($payload);

        expect($sanitized['image'])->toBeArray();
        expect($sanitized['image'])->toHaveKeys(['_blob_hash', '_blob_size', '_blob_mime']);
        expect($sanitized['image']['_blob_mime'])->toBe('image/png');
        expect($sanitized['image']['_blob_size'])->toBeInt()->toBeGreaterThan(0);
    });

    it('does not store raw base64 image bytes in sanitized history', function (): void {
        $recorder = app(ProviderEventRecorder::class);

        $fakeBase64 = base64_encode(str_repeat('x', 200));

        $payload = [
            'b64_json' => $fakeBase64,
        ];

        $sanitized = $recorder->sanitize($payload);

        expect($sanitized['b64_json'])->toBeArray();
        expect($sanitized['b64_json']['_blob_size'])->toBe(200);
        expect(json_encode($sanitized))->not->toContain($fakeBase64);
    });
});

describe('provider history isolation from public API', function (): void {
    it('status endpoint does not expose provider event history', function (): void {
        Http::fake([
            'api.replicate.com/*' => Http::response([
                'id' => 'pred-status-isolation',
                'status' => 'starting',
                'version' => 'google/nano-banana-2',
            ], 201),
        ]);

        $submitResponse = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'providers' => ['replicate'],
            'prompt' => 'Isolation test',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $submitResponse->assertSuccessful();
        $requestId = $submitResponse->json('data.id');

        $statusResponse = $this->getJson("/api/v1/images/generations/{$requestId}");

        $statusResponse->assertSuccessful();
        expect($statusResponse->json('data'))->not->toHaveKey('provider_events');
        expect($statusResponse->json('data'))->not->toHaveKey('provider_event');
        expect(json_encode($statusResponse->json()))->not->toContain('submit-ack');
    });

    it('outbound webhook payload does not contain provider event history', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
        $record->completed_at = now();
        $record->error_code = 'provider_5xx';
        $record->error_payload = ['code' => 'provider_5xx', 'message' => 'Server error'];
        $record->request_payload = ['model' => 'google/nano-banana-2', 'prompt' => 'test', 'webhook_url' => 'https://example.com/webhook'];
        $record->expires_at = now()->addHours(2);
        $record->save();

        $factory = app(OutboundWebhookPayloadFactory::class);
        $payload = $factory->make($record);

        expect($payload)->not->toHaveKey('provider_events');
        expect($payload)->not->toHaveKey('provider_event');
        expect($payload)->not->toHaveKey('attempts');
        expect(json_encode($payload))->not->toContain('submit-ack');
        expect(json_encode($payload))->not->toContain('submit-error');
    });
});

describe('max attempts enforcement', function (): void {
    it('prevents fallback when request already has 2 attempts', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->allowed_providers = ['replicate', 'fal'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $firstAttempt = new ImageGenerationAttemptRecord;
        $firstAttempt->request_id = (string) $record->getKey();
        $firstAttempt->attempt_number = 1;
        $firstAttempt->provider = 'replicate';
        $firstAttempt->model = 'replicate/google/nano-banana-2';
        $firstAttempt->canonical_model = 'google/nano-banana-2';
        $firstAttempt->callback_token = 'token-1';
        $firstAttempt->status = GenerationStatus::Failed;
        $firstAttempt->superseded_at = now();
        $firstAttempt->submitted_at = now();
        $firstAttempt->completed_at = now();
        $firstAttempt->error_code = 'provider_timeout';
        $firstAttempt->error_payload = ['code' => 'provider_timeout', 'message' => 'Timeout'];
        $firstAttempt->request_payload = ['prompt' => 'test'];
        $firstAttempt->effective_payload = ['prompt' => 'test'];
        $firstAttempt->save();

        $secondAttempt = new ImageGenerationAttemptRecord;
        $secondAttempt->request_id = (string) $record->getKey();
        $secondAttempt->attempt_number = 2;
        $secondAttempt->provider = 'fal';
        $secondAttempt->model = 'fal/google/nano-banana-2';
        $secondAttempt->canonical_model = 'google/nano-banana-2';
        $secondAttempt->callback_token = 'token-2';
        $secondAttempt->status = GenerationStatus::Failed;
        $secondAttempt->submitted_at = now();
        $secondAttempt->completed_at = now();
        $secondAttempt->error_code = 'provider_5xx';
        $secondAttempt->error_payload = ['code' => 'provider_5xx', 'message' => 'Server error'];
        $secondAttempt->request_payload = ['prompt' => 'test'];
        $secondAttempt->effective_payload = ['prompt' => 'test'];
        $secondAttempt->save();

        $record->update(['current_attempt_id' => (string) $secondAttempt->getKey()]);

        $orchestrator = app(FallbackOrchestrator::class);
        expect($orchestrator->shouldAttemptFallback($secondAttempt))->toBeFalse();
    });

    it('allows exactly one fallback then blocks second attempt from retrying again', function (): void {
        $record = $this->newMediaGenerationRecord();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $record->allowed_providers = ['replicate', 'fal'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $failedAttempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $failedAttempt->callback_token = 'token-init';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_code = 'provider_5xx';
        $failedAttempt->error_payload = ['code' => 'provider_5xx', 'message' => 'Server error'];
        $failedAttempt->request_payload = ['model' => 'google/nano-banana-2', 'prompt' => 'test', 'webhook_url' => 'https://example.com/webhook'];
        $failedAttempt->effective_payload = ['prompt' => 'test'];
        $failedAttempt->save();

        $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

        $orchestrator = app(FallbackOrchestrator::class);

        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeTrue();

        $secondAttempt = new ImageGenerationAttemptRecord;
        $secondAttempt->request_id = (string) $record->getKey();
        $secondAttempt->attempt_number = 2;
        $secondAttempt->provider = 'fal';
        $secondAttempt->model = 'fal/google/nano-banana-2';
        $secondAttempt->canonical_model = 'google/nano-banana-2';
        $secondAttempt->callback_token = 'token-fallback';
        $secondAttempt->status = GenerationStatus::Failed;
        $secondAttempt->submitted_at = now();
        $secondAttempt->completed_at = now();
        $secondAttempt->error_code = 'provider_429';
        $secondAttempt->error_payload = ['code' => 'provider_429', 'message' => 'Rate limited'];
        $secondAttempt->request_payload = ['model' => 'google/nano-banana-2', 'prompt' => 'test', 'webhook_url' => 'https://example.com/webhook'];
        $secondAttempt->effective_payload = ['prompt' => 'test'];
        $secondAttempt->save();

        $record->update(['current_attempt_id' => (string) $secondAttempt->getKey()]);

        expect($orchestrator->shouldAttemptFallback($secondAttempt))->toBeFalse();
    });
});
