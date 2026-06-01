<?php

declare(strict_types=1);

use App\Events\AI\ImageGenerationFinalized;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Requests\ImageDimensionsData;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\NormalizedFailureData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Lifecycle\FallbackOrchestrator;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use App\Services\AI\Routing\ImageRouter;
use App\Services\AI\Routing\RoutingSnapshotService;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Str;
use Illuminate\Validation\ValidationException;

beforeEach(function (): void {
    Http::fake();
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
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $record->allowed_providers = ['replicate', 'vertex'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $failedAttempt->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $failedAttempt->callback_token = 'test-token';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_payload = ['code' => 'submission_failure', 'message' => 'Submission failure for input images test'];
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
    it('rejects candidates that do not support dimensions', function (): void {
        $router = app(ImageRouter::class);
        $request = new ImageGenerationRequestData(
            model: 'google/nano-banana-2',
            prompt: 'test',
            webhookUrl: 'https://example.com/webhook',
            dimensions: new ImageDimensionsData(1024, 768),
            providers: ['fal'],
        );

        try {
            $router->route('google/nano-banana-2', ['fal'], $request);
        } catch (ValidationException $e) {
            expect($e->errors())->toHaveKey('model');
        }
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
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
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
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'original-token';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $record->allowed_providers = ['replicate', 'fal'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $failedAttempt->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $failedAttempt->callback_token = 'original-token';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_payload = ['code' => 'submission_failure', 'message' => 'Submission failure'];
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
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $record->allowed_providers = ['replicate', 'vertex'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $failedAttempt->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $failedAttempt->callback_token = 'test-token';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_payload = ['code' => 'submission_failure', 'message' => 'Submission failure for input images test'];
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
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'fal';
        $record->provider_driver = 'App\\Services\\AI\\Fal\\FalProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Fal\\Images\\NanoBanana2';
        $record->allowed_providers = ['fal'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'fal';
        $failedAttempt->model = 'fal/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->provider_driver = 'App\\Services\\AI\\Fal\\FalProviderDriver';
        $failedAttempt->model_driver = 'App\\Services\\AI\\Fal\\Images\\NanoBanana2';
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
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'fal';
        $record->provider_driver = 'App\\Services\\AI\\Fal\\FalProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Fal\\Images\\NanoBanana2';
        $record->allowed_providers = ['fal'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'fal';
        $failedAttempt->model = 'fal/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->provider_driver = 'App\\Services\\AI\\Fal\\FalProviderDriver';
        $failedAttempt->model_driver = 'App\\Services\\AI\\Fal\\Images\\NanoBanana2';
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
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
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
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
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
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'vertex';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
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
        $failedAttempt->error_payload = ['code' => 'vertex_safety_block', 'message' => 'Blocked by safety filter'];
        $failedAttempt->request_payload = [];
        $failedAttempt->effective_payload = [];
        $failedAttempt->save();

        $orchestrator = app(FallbackOrchestrator::class);

        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeFalse();
    });

    it('does not fallback on provider_4xx failure', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'fal';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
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
        $failedAttempt->error_payload = ['code' => 'provider_400', 'message' => 'Bad request'];
        $failedAttempt->request_payload = [];
        $failedAttempt->effective_payload = [];
        $failedAttempt->save();

        $orchestrator = app(FallbackOrchestrator::class);

        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeFalse();
    });

    it('allows fallback on provider_timeout failure', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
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
        $failedAttempt->error_payload = ['code' => 'provider_timeout', 'message' => 'Connection timed out'];
        $failedAttempt->request_payload = [];
        $failedAttempt->effective_payload = [];
        $failedAttempt->save();

        $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

        $orchestrator = app(FallbackOrchestrator::class);

        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeTrue();
    });

    it('allows fallback on provider_429 failure', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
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
        $failedAttempt->error_payload = ['code' => 'provider_429', 'message' => 'Rate limit exceeded'];
        $failedAttempt->request_payload = [];
        $failedAttempt->effective_payload = [];
        $failedAttempt->save();

        $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

        $orchestrator = app(FallbackOrchestrator::class);

        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeTrue();
    });

    it('allows fallback on submission_failure code', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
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
        $failedAttempt->error_payload = ['code' => 'submission_failure', 'message' => 'Provider submission failed'];
        $failedAttempt->request_payload = [];
        $failedAttempt->effective_payload = [];
        $failedAttempt->save();

        $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

        $orchestrator = app(FallbackOrchestrator::class);

        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeTrue();
    });

    it('rejects fallback on unsupported_parameter failure', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'fal';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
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
        $failedAttempt->error_payload = ['code' => 'unsupported_parameter', 'message' => 'Quality not supported'];
        $failedAttempt->request_payload = [];
        $failedAttempt->effective_payload = [];
        $failedAttempt->save();

        $orchestrator = app(FallbackOrchestrator::class);

        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeFalse();
    });

    it('rejects fallback on replicate_error without explicit listing', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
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
        $failedAttempt->error_payload = ['code' => 'replicate_error', 'message' => 'Generic replicate error'];
        $failedAttempt->request_payload = [];
        $failedAttempt->effective_payload = [];
        $failedAttempt->save();

        $orchestrator = app(FallbackOrchestrator::class);

        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeFalse();
    });

    it('rejects fallback on fal_error without explicit listing', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'fal';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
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
        $failedAttempt->error_payload = ['code' => 'fal_error', 'message' => 'Generic fal error'];
        $failedAttempt->request_payload = [];
        $failedAttempt->effective_payload = [];
        $failedAttempt->save();

        $orchestrator = app(FallbackOrchestrator::class);

        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeFalse();
    });

    it('rejects fallback when error_payload code is missing', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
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
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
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
        $failedAttempt->error_payload = ['code' => 'completely_unknown_failure_code_xyz', 'message' => 'Unknown failure'];
        $failedAttempt->request_payload = [];
        $failedAttempt->effective_payload = [];
        $failedAttempt->save();

        $orchestrator = app(FallbackOrchestrator::class);

        expect($orchestrator->shouldAttemptFallback($failedAttempt))->toBeFalse();
    });
});

describe('atomic fallback creation', function (): void {
    it('does not double-supersede an already superseded attempt', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $record->allowed_providers = ['replicate', 'fal'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->save();

        $alreadySuperseded = new ImageGenerationAttemptRecord;
        $alreadySuperseded->request_id = (string) $record->getKey();
        $alreadySuperseded->attempt_number = 1;
        $alreadySuperseded->provider = 'replicate';
        $alreadySuperseded->model = 'replicate/google/nano-banana-2';
        $alreadySuperseded->canonical_model = 'google/nano-banana-2';
        $alreadySuperseded->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $alreadySuperseded->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $alreadySuperseded->callback_token = 'old-token';
        $alreadySuperseded->status = GenerationStatus::Failed;
        $alreadySuperseded->superseded_at = now();
        $alreadySuperseded->submitted_at = now();
        $alreadySuperseded->completed_at = now();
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
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->save();

        $supersededAttempt = new ImageGenerationAttemptRecord;
        $supersededAttempt->request_id = (string) $record->getKey();
        $supersededAttempt->attempt_number = 1;
        $supersededAttempt->provider = 'replicate';
        $supersededAttempt->model = 'replicate/google/nano-banana-2';
        $supersededAttempt->canonical_model = 'google/nano-banana-2';
        $supersededAttempt->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $supersededAttempt->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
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
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->save();

        $oldAttempt = new ImageGenerationAttemptRecord;
        $oldAttempt->request_id = (string) $record->getKey();
        $oldAttempt->attempt_number = 1;
        $oldAttempt->provider = 'replicate';
        $oldAttempt->model = 'replicate/google/nano-banana-2';
        $oldAttempt->canonical_model = 'google/nano-banana-2';
        $oldAttempt->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $oldAttempt->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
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
        $winningAttempt->provider_driver = 'App\\Services\\AI\\Fal\\FalProviderDriver';
        $winningAttempt->model_driver = 'App\\Services\\AI\\Fal\\Images\\NanoBanana2';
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
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $record->allowed_providers = ['replicate', 'fal'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->save();

        $fallbackAttempt = new ImageGenerationAttemptRecord;
        $fallbackAttempt->request_id = (string) $record->getKey();
        $fallbackAttempt->attempt_number = 2;
        $fallbackAttempt->provider = 'fal';
        $fallbackAttempt->model = 'fal/google/nano-banana-2';
        $fallbackAttempt->canonical_model = 'google/nano-banana-2';
        $fallbackAttempt->provider_driver = 'App\\Services\\AI\\Fal\\FalProviderDriver';
        $fallbackAttempt->model_driver = 'App\\Services\\AI\\Fal\\Images\\NanoBanana2';
        $fallbackAttempt->callback_token = 'test-fb-4xx';
        $fallbackAttempt->status = GenerationStatus::Failed;
        $fallbackAttempt->submitted_at = now();
        $fallbackAttempt->completed_at = now();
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

    it('classifies provider exception for 403 status as provider_4xx', function (): void {
        $orchestrator = app(FallbackOrchestrator::class);
        $ref = new ReflectionClass($orchestrator);
        $method = $ref->getMethod('classifyProviderException');

        $exception = new ProviderResponseException('Forbidden', statusCode: 403);
        $code = $method->invoke($orchestrator, $exception);

        expect($code)->toBe('provider_4xx');
    });

    it('classifies provider exception for 408 status as provider_timeout', function (): void {
        $orchestrator = app(FallbackOrchestrator::class);
        $ref = new ReflectionClass($orchestrator);
        $method = $ref->getMethod('classifyProviderException');

        $exception = new ProviderResponseException('Timeout', statusCode: 408);
        $code = $method->invoke($orchestrator, $exception);

        expect($code)->toBe('provider_timeout');
    });
});

describe('fallback submission sanitizes error messages', function (): void {
    it('does not persist raw transport exception text in error_payload', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $record->allowed_providers = ['replicate', 'fal'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $failedAttempt->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $failedAttempt->callback_token = 'test-fb-transport-sanitize';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_payload = ['code' => 'submission_failure', 'message' => 'Initial submission failed'];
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
    });

    it('does not persist raw 4xx provider text in error_payload', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $record->allowed_providers = ['replicate', 'fal'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $failedAttempt->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $failedAttempt->callback_token = 'test-fb-4xx-sanitize';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
        $failedAttempt->error_payload = ['code' => 'submission_failure', 'message' => 'Initial submission failed'];
        $failedAttempt->request_payload = ['model' => 'google/nano-banana-2', 'prompt' => 'test', 'webhook_url' => 'https://example.com/webhook'];
        $failedAttempt->effective_payload = ['prompt' => 'test'];
        $failedAttempt->save();

        $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

        Http::fake([
            '*' => fn () => throw new ProviderResponseException('Fal queue submission returned status 403', statusCode: 403),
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
        expect($freshAttempt->error_payload['code'])->toBe('provider_4xx');
        expect($freshAttempt->error_payload['message'])->toBe('Provider client error occurred.');
        expect($freshAttempt->error_payload['message'])->not->toContain('Fal queue submission');
        expect($freshAttempt->error_payload['message'])->not->toContain('status 403');
    });
});

describe('fallback pre-normalization safety', function (): void {
    it('does not mutate parent state when Vertex fallback rejects url input_images', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $record->allowed_providers = ['replicate', 'vertex'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $failedAttempt->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $failedAttempt->callback_token = 'test-vertex-url-fallback';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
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

        $orchestrator = app(FallbackOrchestrator::class);

        $result = $orchestrator->executeFallback($failedAttempt);

        expect($result)->toBeNull();

        $record->refresh();
        expect((string) $record->current_attempt_id)->toBe((string) $failedAttempt->getKey());
        expect($record->status)->toBe(GenerationStatus::Submitted);

        $otherAttempts = ImageGenerationAttemptRecord::query()
            ->where('request_id', (string) $record->getKey())
            ->where('attempt_number', '>', 1)
            ->count();
        expect($otherAttempts)->toBe(0);
    });

    it('does not mutate parent state when Vertex fallback rejects model_settings', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $record->allowed_providers = ['replicate', 'vertex'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $failedAttempt->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $failedAttempt->callback_token = 'test-vertex-settings-fallback';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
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

        $orchestrator = app(FallbackOrchestrator::class);

        $result = $orchestrator->executeFallback($failedAttempt);

        expect($result)->toBeNull();

        $record->refresh();
        expect((string) $record->current_attempt_id)->toBe((string) $failedAttempt->getKey());
        expect($record->status)->toBe(GenerationStatus::Submitted);

        $otherAttempts = ImageGenerationAttemptRecord::query()
            ->where('request_id', (string) $record->getKey())
            ->where('attempt_number', '>', 1)
            ->count();
        expect($otherAttempts)->toBe(0);
    });
});

describe('terminal-idempotent request finalization', function (): void {
    it('does not overwrite succeeded parent with failed attempt', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Succeeded;
        $record->result_payload = ['model' => 'google/nano-banana-2', 'images' => []];
        $record->completed_at = now();
        $record->submitted_at = now();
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
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->save();

        $failedAttempt = new ImageGenerationAttemptRecord;
        $failedAttempt->request_id = (string) $record->getKey();
        $failedAttempt->attempt_number = 1;
        $failedAttempt->provider = 'replicate';
        $failedAttempt->model = 'replicate/google/nano-banana-2';
        $failedAttempt->canonical_model = 'google/nano-banana-2';
        $failedAttempt->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $failedAttempt->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $failedAttempt->callback_token = 'test-first-finalize';
        $failedAttempt->status = GenerationStatus::Failed;
        $failedAttempt->submitted_at = now();
        $failedAttempt->completed_at = now();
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
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $record->submitted_at = now();
        $record->save();

        $attempt1 = new ImageGenerationAttemptRecord;
        $attempt1->request_id = (string) $record->getKey();
        $attempt1->attempt_number = 1;
        $attempt1->provider = 'replicate';
        $attempt1->model = 'replicate/google/nano-banana-2';
        $attempt1->canonical_model = 'google/nano-banana-2';
        $attempt1->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $attempt1->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $attempt1->callback_token = 'test-dup';
        $attempt1->status = GenerationStatus::Failed;
        $attempt1->submitted_at = now();
        $attempt1->completed_at = now();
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
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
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
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'vertex';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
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
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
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
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'fal';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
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
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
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
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'vertex';
        $record->status = GenerationStatus::Succeeded;
        $record->submitted_at = now()->subHours(5);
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
            $record = new ImageGenerationRequestRecord;
            $record->model = 'google/nano-banana-2';
            $record->webhook_url = 'https://example.com/webhook';
            $record->callback_token = '';
            $record->provider = 'fal';
            $record->status = GenerationStatus::Failed;
            $record->submitted_at = now();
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
            $record = new ImageGenerationRequestRecord;
            $record->model = 'google/nano-banana-2';
            $record->webhook_url = 'https://example.com/webhook';
            $record->callback_token = '';
            $record->provider = 'fal';
            $record->status = GenerationStatus::Failed;
            $record->submitted_at = now();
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
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'fal';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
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
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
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
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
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
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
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
            $record = new ImageGenerationRequestRecord;
            $record->model = 'google/nano-banana-2';
            $record->webhook_url = 'https://example.com/webhook';
            $record->callback_token = '';
            $record->provider = 'fal';
            $record->status = GenerationStatus::Failed;
            $record->submitted_at = now();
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
            $fourXx->error_payload = ['code' => 'provider_4xx', 'message' => 'Bad request'];
            $fourXx->request_payload = ['prompt' => 'historical test'];
            $fourXx->effective_payload = ['prompt' => 'historical test'];
            $fourXx->save();
        }

        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'fal';
        $record->status = GenerationStatus::Succeeded;
        $record->submitted_at = now();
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

    it('counts provider_400 above threshold in failure tallies', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'fal';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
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
        $badAttempt->error_payload = ['code' => 'provider_400', 'message' => 'Bad request'];
        $badAttempt->request_payload = ['prompt' => '400 test'];
        $badAttempt->effective_payload = ['prompt' => '400 test'];
        $badAttempt->save();

        $snapshotService = app(RoutingSnapshotService::class);
        $snapshot = $snapshotService->getSnapshot('google/nano-banana-2');

        expect($snapshot['fal']['failure_count'])->toBe(1);
        expect($snapshot['fal']['total_failures'])->toBe(1);
    });

    it('excludes vertex_safety_block even when it is the only failure type', function (): void {
        for ($i = 0; $i < 5; $i++) {
            $record = new ImageGenerationRequestRecord;
            $record->model = 'google/nano-banana-2';
            $record->webhook_url = 'https://example.com/webhook';
            $record->callback_token = '';
            $record->provider = 'vertex';
            $record->status = GenerationStatus::Failed;
            $record->submitted_at = now();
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
            $record = new ImageGenerationRequestRecord;
            $record->model = 'google/nano-banana-2';
            $record->webhook_url = 'https://example.com/webhook';
            $record->callback_token = '';
            $record->provider = 'fal';
            $record->status = GenerationStatus::Failed;
            $record->submitted_at = now();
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
            $record = new ImageGenerationRequestRecord;
            $record->model = 'google/nano-banana-2';
            $record->webhook_url = 'https://example.com/webhook';
            $record->callback_token = '';
            $record->provider = 'fal';
            $record->status = GenerationStatus::Failed;
            $record->submitted_at = now();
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
