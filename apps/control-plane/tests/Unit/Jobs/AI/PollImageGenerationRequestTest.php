<?php

declare(strict_types=1);

use App\Exceptions\MediaPipelineException;
use App\Jobs\AI\PollImageGenerationRequest;
use App\Models\ApiKey;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationDeliveryEvent;
use App\Models\ImageGenerationProviderEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Models\Project;
use App\Services\AI\Base\AbstractProviderDriver;
use App\Services\AI\Data\Internal\ProviderWebhookEnvelopeData;
use App\Services\AI\Enums\ClientWebhookDeliveryStatus;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Helpers\ProviderEventRecorder;
use App\Services\AI\Lifecycle\FallbackOrchestrator;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use App\Services\AI\ProviderDispatcher;
use App\Services\AI\ProviderRegistry;
use App\Services\AI\Providers\Fal\Images\AbstractFalImageModelDriver;
use App\Services\AI\Providers\Fal\Images\NanoBanana2;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Bus;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;

function scopePollRequest(ImageGenerationRequestRecord $record): void
{
    $project = Project::factory()->create();
    $apiKey = ApiKey::factory()->for($project)->create();
    $record->project_id = (string) $project->getKey();
    $record->api_key_id = (string) $apiKey->getKey();
}

beforeEach(function (): void {
    config()->set('services.fal.api_key', 'test-fal-key');
    config()->set('services.fal.base_url', 'https://queue.fal.run');
});

it('is dispatchable via static dispatch method', function (): void {
    Bus::fake();

    $record = new ImageGenerationRequestRecord;
    scopePollRequest($record);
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

it('does not poll provider status after the original key is revoked', function (): void {
    [$record, $attempt] = pollRecordAndAttempt();
    DB::table('api_keys')->where('id', $record->api_key_id)->update(['revoked_at' => now()]);
    Http::fake();

    $job = new PollImageGenerationRequest((string) $record->getKey());
    $job->handle(
        app(ProviderRegistry::class),
        app(ProviderDispatcher::class),
        app(StateTransitionService::class),
        app(ResultFinalizer::class),
        app(FallbackOrchestrator::class),
        app(ProviderEventRecorder::class),
    );

    Http::assertNothingSent();
    expect($attempt->fresh()->last_polled_at)->toBeNull();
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
    scopePollRequest($record);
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

it('no-ops without polling once the generation deadline has passed', function (): void {
    Http::fake();

    $record = new ImageGenerationRequestRecord;
    scopePollRequest($record);
    $record->model = 'google/nano-banana-2';
    $record->provider = 'fal';
    $record->status = GenerationStatus::Submitted;
    $record->expires_at = now()->subMinute();
    $record->save();

    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $record->getKey();
    $attempt->attempt_number = 1;
    $attempt->provider = 'fal';
    $attempt->model = 'fal/google/nano-banana-2';
    $attempt->canonical_model = 'google/nano-banana-2';
    $attempt->status = GenerationStatus::Submitted;
    $attempt->submitted_at = now();
    $attempt->save();

    $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

    $job = new PollImageGenerationRequest((string) $record->getKey());
    $job->handle(
        app(ProviderRegistry::class),
        app(ProviderDispatcher::class),
        app(StateTransitionService::class),
        app(ResultFinalizer::class),
        app(FallbackOrchestrator::class),
        app(ProviderEventRecorder::class),
    );

    Http::assertNothingSent();
    expect($attempt->refresh()->last_polled_at)->toBeNull();
});

function pollRecordAndAttempt(array $recordOverrides = [], array $attemptOverrides = []): array
{
    $record = new ImageGenerationRequestRecord;
    scopePollRequest($record);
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

    foreach ($recordOverrides as $key => $value) {
        $record->{$key} = $value;
    }

    assertGenerationDeadline($record);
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

    foreach ($attemptOverrides as $key => $value) {
        $attempt->{$key} = $value;
    }

    $attempt->save();

    $record->forceFill(['current_attempt_id' => (string) $attempt->getKey()])->save();

    return [$record->refresh(), $attempt->refresh()];
}

function assertGenerationDeadline(ImageGenerationRequestRecord $record): void
{
    if ($record->expires_at === null) {
        assignGenerationDeadline($record);
    }
}

it('no-ops for a terminal request', function (): void {
    Http::fake();

    [$record] = pollRecordAndAttempt(['status' => GenerationStatus::Succeeded]);

    $job = new PollImageGenerationRequest((string) $record->getKey());
    $job->handle(
        app(ProviderRegistry::class),
        app(ProviderDispatcher::class),
        app(StateTransitionService::class),
        app(ResultFinalizer::class),
        app(FallbackOrchestrator::class),
        app(ProviderEventRecorder::class),
    );

    Http::assertNothingSent();
});

it('no-ops when the record has no current attempt', function (): void {
    Http::fake();

    [$record] = pollRecordAndAttempt();
    $record->forceFill(['current_attempt_id' => null])->save();

    $job = new PollImageGenerationRequest((string) $record->getKey());
    $job->handle(
        app(ProviderRegistry::class),
        app(ProviderDispatcher::class),
        app(StateTransitionService::class),
        app(ResultFinalizer::class),
        app(FallbackOrchestrator::class),
        app(ProviderEventRecorder::class),
    );

    Http::assertNothingSent();
});

it('recovers the parent for a terminal current attempt', function (): void {
    Http::fake();

    [$record] = pollRecordAndAttempt([], ['status' => GenerationStatus::Succeeded]);

    $job = new PollImageGenerationRequest((string) $record->getKey());
    $job->handle(
        app(ProviderRegistry::class),
        app(ProviderDispatcher::class),
        app(StateTransitionService::class),
        app(ResultFinalizer::class),
        app(FallbackOrchestrator::class),
        app(ProviderEventRecorder::class),
    );

    expect($record->refresh()->status)->toBe(GenerationStatus::Succeeded);
});

it('no-ops for a superseded attempt', function (): void {
    Http::fake();

    [$record, $attempt] = pollRecordAndAttempt([], ['status' => GenerationStatus::Submitted]);
    $attempt->forceFill(['superseded_at' => now()])->save();

    $job = new PollImageGenerationRequest((string) $record->getKey());
    $job->handle(
        app(ProviderRegistry::class),
        app(ProviderDispatcher::class),
        app(StateTransitionService::class),
        app(ResultFinalizer::class),
        app(FallbackOrchestrator::class),
        app(ProviderEventRecorder::class),
    );

    Http::assertNothingSent();
});

it('records a polling error and throws a generic retryable exception on provider failure', function (): void {
    Http::fake(['queue.fal.run/*' => Http::response(['error' => 'boom'], 500)]);

    [$record] = pollRecordAndAttempt();

    $job = new PollImageGenerationRequest((string) $record->getKey());

    expect(fn () => $job->handle(
        app(ProviderRegistry::class),
        app(ProviderDispatcher::class),
        app(StateTransitionService::class),
        app(ResultFinalizer::class),
        app(FallbackOrchestrator::class),
        app(ProviderEventRecorder::class),
    ))->toThrow(MediaPipelineException::class);

    expect(ImageGenerationProviderEvent::query()->where('event_kind', 'polling-error')->count())->toBeGreaterThanOrEqual(1);
});

it('records a polling error and throws a generic retryable exception on transport failure', function (): void {
    Http::fake(fn () => throw new ConnectionException('down'));

    [$record] = pollRecordAndAttempt();

    $job = new PollImageGenerationRequest((string) $record->getKey());

    expect(fn () => $job->handle(
        app(ProviderRegistry::class),
        app(ProviderDispatcher::class),
        app(StateTransitionService::class),
        app(ResultFinalizer::class),
        app(FallbackOrchestrator::class),
        app(ProviderEventRecorder::class),
    ))->toThrow(MediaPipelineException::class);

    expect(ImageGenerationProviderEvent::query()->where('event_kind', 'polling-error')->count())->toBeGreaterThanOrEqual(1);
});

it('correlates typed poll responses before recording or interpreting them', function (
    ?string $attemptJob,
    ?string $returnedJob,
    ?string $returnedRequest,
    bool $accepted,
    array $parentChanges = [],
    array $attemptChanges = [],
): void {
    [$record, $attempt] = pollRecordAndAttempt([], [
        'provider_job_id' => $attemptJob,
        'provider_request_id' => 'submission-id',
    ]);
    $provider = $this->createMock(AbstractProviderDriver::class);
    $provider->method('key')->willReturn('fal');
    $provider->method('models')->willReturn([NanoBanana2::model() => NanoBanana2::class]);
    $provider->expects($this->once())->method('poll')->willReturnCallback(function () use ($record, $attempt, $parentChanges, $attemptChanges, $returnedRequest, $returnedJob): ProviderWebhookEnvelopeData {
        if ($parentChanges !== []) {
            $record->forceFill($parentChanges)->save();
        }
        if ($attemptChanges !== []) {
            $attempt->forceFill($attemptChanges)->save();
        }

        return new ProviderWebhookEnvelopeData(
            providerEventId: null,
            providerRequestId: $returnedRequest,
            providerJobId: $returnedJob,
            callbackToken: null,
            payload: ['status' => 'IN_PROGRESS'],
        );
    });

    if (! $accepted) {
        $model = $this->createMock(AbstractFalImageModelDriver::class);
        $model->expects($this->never())->method('interpretLifecyclePayload');
        $this->app->instance(NanoBanana2::class, $model);
    }

    (new PollImageGenerationRequest((string) $record->getKey()))->handle(
        new ProviderRegistry([$provider]),
        app(ProviderDispatcher::class),
        app(StateTransitionService::class),
        app(ResultFinalizer::class),
        app(FallbackOrchestrator::class),
        app(ProviderEventRecorder::class),
    );

    $events = ImageGenerationProviderEvent::query()->where('request_id', $record->getKey());
    expect($events->count())->toBe($accepted ? 1 : 0)
        ->and($attempt->refresh()->status)->toBe($accepted ? GenerationStatus::Processing : GenerationStatus::Submitted)
        ->and($attempt->last_polled_at !== null)->toBe($accepted)
        ->and($attempt->price_amount_micros)->toBeNull()
        ->and($record->refresh()->status)->toBe(GenerationStatus::Submitted)
        ->and($record->billing_contribution_amount)->toBeNull()
        ->and($record->billing_contribution_provenance)->toBeNull();
})->with([
    'different job despite matching submission' => ['req-int-poll', 'other-job', 'submission-id', false],
    'different job from parent target alone' => [null, 'other-job', null, false],
    'different attempt from parent target' => ['other-job', 'req-int-poll', null, false],
    'different current attempt' => ['req-int-poll', 'req-int-poll', null, false, ['current_attempt_id' => null]],
    'changed provider' => ['req-int-poll', 'req-int-poll', null, false, [], ['provider' => 'replicate']],
    'changed job during poll' => ['req-int-poll', 'req-int-poll', null, false, [], ['provider_job_id' => 'new-job']],
    'matching job with separate request identifier' => ['req-int-poll', 'req-int-poll', 'poll-id', true],
    'only parent target known' => [null, 'req-int-poll', 'req-int-poll', true],
    'no identifiers echoed' => ['req-int-poll', null, null, true],
]);

it('stops after polling when the attempt was superseded by another connection', function (): void {
    [$record, $attempt] = pollRecordAndAttempt();

    Http::fake([
        'queue.fal.run/*' => function () use ($attempt) {
            DB::table('image_generation_attempts')
                ->where('id', (string) $attempt->getKey())
                ->update(['superseded_at' => now()]);

            return Http::response(['request_id' => 'req-int-poll', 'status' => 'IN_PROGRESS'], 200);
        },
    ]);

    $job = new PollImageGenerationRequest((string) $record->getKey());
    $job->handle(
        app(ProviderRegistry::class),
        app(ProviderDispatcher::class),
        app(StateTransitionService::class),
        app(ResultFinalizer::class),
        app(FallbackOrchestrator::class),
        app(ProviderEventRecorder::class),
    );

    expect($attempt->refresh()->last_polled_at)->toBeNull()
        ->and(ImageGenerationProviderEvent::query()->where('request_id', $record->getKey())->exists())->toBeFalse();
});

it('finalizes the parent when a terminal failure has no fallback candidate', function (): void {
    [$record, $attempt] = pollRecordAndAttempt();

    Http::fake([
        'queue.fal.run/*' => Http::response(['request_id' => 'req-int-poll', 'status' => 'ERROR', 'error' => 'boom'], 200),
        'https://example.com/webhook' => Http::response('', 204),
    ]);

    $job = new PollImageGenerationRequest((string) $record->getKey());
    $job->handle(
        app(ProviderRegistry::class),
        app(ProviderDispatcher::class),
        app(StateTransitionService::class),
        app(ResultFinalizer::class),
        app(FallbackOrchestrator::class),
        app(ProviderEventRecorder::class),
    );

    expect($attempt->refresh()->status)->toBe(GenerationStatus::Failed);
    expect($record->refresh()->status)->toBe(GenerationStatus::Failed);
    $delivery = ImageGenerationDeliveryEvent::query()->where('request_id', (string) $record->getKey())->sole();
    expect($delivery->status)->toBe(ClientWebhookDeliveryStatus::Delivered);
    expect($delivery->response_status_code)->toBe(204);
});

it('reaches the finalizer on a retried identical terminal polling payload', function (): void {
    [$record, $attempt] = pollRecordAndAttempt();

    Http::fake([
        'queue.fal.run/*' => Http::response(['request_id' => 'req-int-poll', 'status' => 'ERROR', 'error' => 'boom'], 200),
        'https://example.com/webhook' => Http::response('', 204),
    ]);

    $recorder = app(ProviderEventRecorder::class);
    $payload = ['request_id' => 'req-int-poll', 'status' => 'ERROR'];
    $payloadHash = $recorder->payloadHash((string) $record->getKey(), $payload);

    DB::table('image_generation_provider_events')->insert([
        'id' => (string) (new ImageGenerationProviderEvent)->newUniqueId(),
        'request_id' => (string) $record->getKey(),
        'attempt_id' => (string) $attempt->getKey(),
        'provider' => 'fal',
        'event_kind' => 'polling',
        'payload_hash' => $payloadHash,
        'payload' => json_encode($payload),
        'status' => 'accepted',
        'processed_at' => now(),
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    $job = new PollImageGenerationRequest((string) $record->getKey());
    $job->handle(
        app(ProviderRegistry::class),
        app(ProviderDispatcher::class),
        app(StateTransitionService::class),
        app(ResultFinalizer::class),
        app(FallbackOrchestrator::class),
        $recorder,
    );

    expect($record->refresh()->status)->toBe(GenerationStatus::Failed);
    $delivery = ImageGenerationDeliveryEvent::query()->where('request_id', (string) $record->getKey())->sole();
    expect($delivery->status)->toBe(ClientWebhookDeliveryStatus::Delivered);
    expect($delivery->response_status_code)->toBe(204);
    expect(ImageGenerationProviderEvent::query()->where('event_kind', 'polling')->count())->toBeGreaterThanOrEqual(2);
});
