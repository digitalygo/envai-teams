<?php

declare(strict_types=1);

use App\Jobs\AI\PollImageGenerationRequest;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Helpers\ProviderEventRecorder;
use App\Services\AI\Lifecycle\FallbackOrchestrator;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use App\Services\AI\ProviderDispatcher;
use App\Services\AI\ProviderRegistry;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Bus;
use Illuminate\Support\Facades\Http;

beforeEach(function (): void {
    config()->set('services.fal.api_key', 'test-fal-key');
    config()->set('services.fal.base_url', 'https://queue.fal.run');
});

it('is dispatchable via static dispatch method', function (): void {
    Bus::fake();

    $record = new ImageGenerationRequestRecord;
    $record->model = 'google/nano-banana-2';
    $record->webhook_url = 'https://example.com/webhook';
    $record->callback_token = '';
    $record->provider = 'replicate';
    $record->status = GenerationStatus::Submitted;
    $record->submitted_at = now();
    $record->request_payload = ['model' => 'google/nano-banana-2'];
    $record->save();

    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $record->getKey();
    $attempt->attempt_number = 1;
    $attempt->provider = 'replicate';
    $attempt->model = 'replicate/google/nano-banana-2';
    $attempt->canonical_model = 'google/nano-banana-2';
    $attempt->callback_token = '';
    $attempt->status = GenerationStatus::Submitted;
    $attempt->submitted_at = now();
    $attempt->save();

    $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

    PollImageGenerationRequest::dispatch((string) $record->getKey());

    Bus::assertDispatched(PollImageGenerationRequest::class, function (PollImageGenerationRequest $job) use ($record): bool {
        return $job->requestId === (string) $record->getKey();
    });
});

it('dispatch matches command invocation pattern', function (): void {
    Bus::fake();

    $id = 'igr_01ARZ3NDEKTSV4RRFFQ69G5FAV';

    PollImageGenerationRequest::dispatch($id);

    Bus::assertDispatched(PollImageGenerationRequest::class, function (PollImageGenerationRequest $job) use ($id): bool {
        return $job->requestId === $id;
    });
});

it('polls Fal provider with canonical request model, concrete attempt model, and stale old FQCNs', function (): void {
    Http::fake([
        'queue.fal.run/*' => Http::response([
            'request_id' => 'req-int-poll',
            'status' => 'IN_PROGRESS',
        ], 200),
    ]);

    $record = new ImageGenerationRequestRecord;
    $record->model = 'google/nano-banana-2';
    $record->webhook_url = 'https://example.com/webhook';
    $record->provider = 'fal';
    $record->provider_driver = 'App\\Services\\AI\\Fal\\FalProviderDriver';
    $record->model_driver = 'App\\Services\\AI\\Fal\\Images\\NanoBanana2';
    $record->provider_job_id = 'req-int-poll';
    $record->callback_token = 'test-token';
    $record->status = GenerationStatus::Submitted;
    $record->submitted_at = now();
    $record->request_payload = ['prompt' => 'A test prompt'];
    $record->save();

    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $record->getKey();
    $attempt->attempt_number = 1;
    $attempt->provider = 'fal';
    $attempt->model = 'fal/google/nano-banana-2';
    $attempt->canonical_model = 'google/nano-banana-2';
    $attempt->provider_driver = 'App\\Services\\AI\\Fal\\FalProviderDriver';
    $attempt->model_driver = 'App\\Services\\AI\\Fal\\Images\\NanoBanana2';
    $attempt->callback_token = 'test-token';
    $attempt->status = GenerationStatus::Submitted;
    $attempt->submitted_at = now();
    $attempt->request_payload = ['prompt' => 'A test prompt'];
    $attempt->save();

    $record->current_attempt_id = (string) $attempt->getKey();
    $record->save();

    $job = new PollImageGenerationRequest((string) $record->getKey());
    $job->handle(
        app(ProviderRegistry::class),
        app(ProviderDispatcher::class),
        app(StateTransitionService::class),
        app(ResultFinalizer::class),
        app(FallbackOrchestrator::class),
        app(ProviderEventRecorder::class),
    );

    Http::assertSent(function (Request $request): bool {
        return str_contains($request->url(), 'queue.fal.run');
    });

    $fresh = ImageGenerationAttemptRecord::query()->find($attempt->getKey());

    expect($fresh->last_polled_at)->not->toBeNull();
    expect($fresh->status)->toBe(GenerationStatus::Processing);
});
