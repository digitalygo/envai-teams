<?php

declare(strict_types=1);

use App\Exceptions\MediaPipelineException;
use App\Jobs\AI\PollImageGenerationRequest;
use App\Jobs\AI\ProcessProviderWebhookEvent;
use App\Models\ApiKey;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationProviderEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Models\MediaBillingAggregate;
use App\Models\Project;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Enums\ProviderEventStatus;
use App\Services\AI\Helpers\ProviderEventRecorder;
use App\Services\AI\Lifecycle\FallbackOrchestrator;
use App\Services\AI\Lifecycle\ProviderWebhookProcessor;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use App\Services\AI\ProviderDispatcher;
use App\Services\AI\ProviderRegistry;
use App\Services\Media\Contracts\MediaKeyStore;
use App\Services\Media\StagedUploadService;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Str;
use Tests\Support\InMemoryMediaKeyStore;

beforeEach(function (): void {
    $this->originalQueueDefault = config('queue.default');
    $this->originalEncryptionEnabled = config('envai.media.encryption_enabled');
    config()->set('queue.default', 'database');
    config()->set('envai.media.encryption_enabled', false);
    config()->set('services.replicate.api_token', 'test-replicate-token');
});

afterEach(function (): void {
    config()->set('queue.default', $this->originalQueueDefault ?? 'sync');
    config()->set('envai.media.encryption_enabled', $this->originalEncryptionEnabled ?? false);
});

function createWorkerWebhookSetup(?DateTimeInterface $expiresAt = null, array $payload = ['id' => 'job-worker', 'status' => 'failed', 'error' => 'boom']): array
{
    $project = Project::factory()->create();
    $apiKey = ApiKey::factory()->for($project)->create();

    $record = new ImageGenerationRequestRecord;
    $record->project_id = (string) $project->getKey();
    $record->api_key_id = (string) $apiKey->getKey();
    $record->model = 'google/nano-banana-2';
    $record->webhook_url = 'https://example.com/webhook';
    $record->provider = 'replicate';
    $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
    $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
    $record->provider_job_id = 'job-worker';
    $record->status = GenerationStatus::Processing;
    $record->submitted_at = now();
    assignGenerationDeadline($record, $expiresAt);
    $record->save();

    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $record->getKey();
    $attempt->attempt_number = 1;
    $attempt->provider = 'replicate';
    $attempt->model = 'replicate/google/nano-banana-2';
    $attempt->canonical_model = 'google/nano-banana-2';
    $attempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
    $attempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
    $attempt->callback_token = 'tok-'.Str::random(8);
    $attempt->provider_job_id = 'job-worker';
    $attempt->provider_request_id = 'job-worker';
    $attempt->status = GenerationStatus::Submitted;
    $attempt->submitted_at = now();
    $attempt->save();

    $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

    $event = ImageGenerationProviderEvent::query()->create([
        'request_id' => (string) $record->getKey(),
        'attempt_id' => (string) $attempt->getKey(),
        'provider' => 'replicate',
        'provider_event_id' => null,
        'provider_job_id' => 'job-worker',
        'event_kind' => 'webhook',
        'payload_hash' => hash('sha256', Str::random(16)),
        'payload' => $payload,
        'processed_at' => null,
        'status' => ProviderEventStatus::Queued->value,
    ]);

    return compact('project', 'apiKey', 'record', 'attempt', 'event');
}

it('no-ops safely for a missing or purged event id', function (): void {
    $job = new ProcessProviderWebhookEvent('ipe_01ARZ3NDEKTSV4RRFFQ69G5FAV');
    $job->handle(app(ProviderWebhookProcessor::class));

    expect(ImageGenerationProviderEvent::query()->count())->toBe(0);
});

it('no-ops at and after the exact expires_at deadline without extending retention', function (): void {
    $exact = createWorkerWebhookSetup(now());
    (new ProcessProviderWebhookEvent((string) $exact['event']->getKey()))->handle(app(ProviderWebhookProcessor::class));

    expect($exact['record']->fresh()->status)->toBe(GenerationStatus::Processing)
        ->and($exact['event']->fresh()->status)->toBe(ProviderEventStatus::Queued->value);

    $past = createWorkerWebhookSetup(now()->subSecond());
    (new ProcessProviderWebhookEvent((string) $past['event']->getKey()))->handle(app(ProviderWebhookProcessor::class));

    expect($past['record']->fresh()->status)->toBe(GenerationStatus::Processing)
        ->and($past['event']->fresh()->status)->toBe(ProviderEventStatus::Queued->value);
});

it('no-ops when the attempt is superseded or not current', function (): void {
    $superseded = createWorkerWebhookSetup();
    $superseded['attempt']->update(['superseded_at' => now()]);

    (new ProcessProviderWebhookEvent((string) $superseded['event']->getKey()))->handle(app(ProviderWebhookProcessor::class));
    expect($superseded['record']->fresh()->status)->toBe(GenerationStatus::Processing)
        ->and($superseded['event']->fresh()->status)->toBe(ProviderEventStatus::Queued->value);

    $nonCurrent = createWorkerWebhookSetup();
    $nonCurrent['record']->update(['current_attempt_id' => 'iga_01ARZ3NDEKTSV4RRFFQ69G5FAV']);

    (new ProcessProviderWebhookEvent((string) $nonCurrent['event']->getKey()))->handle(app(ProviderWebhookProcessor::class));
    expect($nonCurrent['record']->fresh()->status)->toBe(GenerationStatus::Processing)
        ->and($nonCurrent['event']->fresh()->status)->toBe(ProviderEventStatus::Queued->value);
});

it('fails closed when the generation encryption key is missing at worker execution time', function (): void {
    $keyStore = new InMemoryMediaKeyStore;
    app()->instance(MediaKeyStore::class, $keyStore);
    config()->set('envai.media.encryption_enabled', true);

    $project = Project::factory()->create();
    $apiKey = ApiKey::factory()->for($project)->create();

    $record = new ImageGenerationRequestRecord;
    $record->project_id = (string) $project->getKey();
    $record->api_key_id = (string) $apiKey->getKey();
    $record->model = 'google/nano-banana-2';
    $record->provider = 'replicate';
    $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
    $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
    $record->status = GenerationStatus::Processing;
    $record->submitted_at = now();
    assignGenerationDeadline($record);
    $record->save();

    $keyStore->put('generation:'.$record->getKey(), random_bytes(32), now()->addHours(2));
    $record->webhook_url = 'https://example.com/webhook';
    $record->save();

    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $record->getKey();
    $attempt->attempt_number = 1;
    $attempt->provider = 'replicate';
    $attempt->model = 'replicate/google/nano-banana-2';
    $attempt->canonical_model = 'google/nano-banana-2';
    $attempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
    $attempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
    $attempt->callback_token = 'tok-key-lost';
    $attempt->provider_job_id = 'job-key-lost';
    $attempt->status = GenerationStatus::Submitted;
    $attempt->submitted_at = now();
    $attempt->save();

    $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

    $event = ImageGenerationProviderEvent::query()->create([
        'request_id' => (string) $record->getKey(),
        'attempt_id' => (string) $attempt->getKey(),
        'provider' => 'replicate',
        'event_kind' => 'webhook',
        'payload_hash' => hash('sha256', 'key-lost'),
        'payload' => ['id' => 'job-key-lost', 'status' => 'failed', 'error' => 'boom'],
        'status' => ProviderEventStatus::Queued->value,
    ]);

    app(StagedUploadService::class)->deleteGenerationKey((string) $record->getKey());

    (new ProcessProviderWebhookEvent((string) $event->getKey()))->handle(app(ProviderWebhookProcessor::class));

    expect($record->fresh()->status)->toBe(GenerationStatus::Processing)
        ->and($event->fresh()->status)->toBe(ProviderEventStatus::FailedProcessing->value);
});

it('persists reloads and processes an encrypted webhook payload with the generation key factory', function (): void {
    $keyStore = new InMemoryMediaKeyStore;
    app()->instance(MediaKeyStore::class, $keyStore);
    config()->set('envai.media.encryption_enabled', true);

    $project = Project::factory()->create();
    $apiKey = ApiKey::factory()->for($project)->create();

    $record = new ImageGenerationRequestRecord;
    $record->project_id = (string) $project->getKey();
    $record->api_key_id = (string) $apiKey->getKey();
    $record->model = 'google/nano-banana-2';
    $record->provider = 'replicate';
    $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
    $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
    $record->status = GenerationStatus::Processing;
    $record->submitted_at = now();
    assignGenerationDeadline($record);
    $record->save();

    $keyStore->put('generation:'.$record->getKey(), random_bytes(32), now()->addHours(2));
    $record->webhook_url = 'https://example.com/webhook';
    $record->save();

    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $record->getKey();
    $attempt->attempt_number = 1;
    $attempt->provider = 'replicate';
    $attempt->model = 'replicate/google/nano-banana-2';
    $attempt->canonical_model = 'google/nano-banana-2';
    $attempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
    $attempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
    $attempt->callback_token = 'tok-encrypted';
    $attempt->provider_job_id = 'job-encrypted';
    $attempt->provider_request_id = 'job-encrypted';
    $attempt->status = GenerationStatus::Submitted;
    $attempt->submitted_at = now();
    $attempt->save();

    $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

    $event = ImageGenerationProviderEvent::query()->create([
        'request_id' => (string) $record->getKey(),
        'attempt_id' => (string) $attempt->getKey(),
        'provider' => 'replicate',
        'event_kind' => 'webhook',
        'payload_hash' => hash('sha256', 'encrypted'),
        'payload' => ['id' => 'job-encrypted', 'status' => 'failed', 'error' => 'encrypted-body-marker'],
        'status' => ProviderEventStatus::Queued->value,
    ]);

    $rawPayload = (string) DB::table('image_generation_provider_events')->where('id', $event->getKey())->value('payload');
    expect($rawPayload)->not->toContain('encrypted-body-marker')
        ->and($rawPayload)->not->toContain('job-encrypted')
        ->and($event->fresh()->payload)->toBe(['id' => 'job-encrypted', 'status' => 'failed', 'error' => 'encrypted-body-marker']);

    (new ProcessProviderWebhookEvent((string) $event->getKey()))->handle(app(ProviderWebhookProcessor::class));

    expect($record->fresh()->status)->toBe(GenerationStatus::Failed)
        ->and($event->fresh()->status)->toBe(ProviderEventStatus::Accepted->value)
        ->and((string) DB::table('image_generation_provider_events')->where('id', $event->getKey())->value('payload'))->not->toContain('encrypted-body-marker');
});

it('respects live vs stale processing leases', function (): void {
    $live = createWorkerWebhookSetup();
    DB::table('image_generation_provider_events')
        ->where('id', $live['event']->getKey())
        ->update(['status' => ProviderEventStatus::Processing->value, 'updated_at' => now()]);

    (new ProcessProviderWebhookEvent((string) $live['event']->getKey()))->handle(app(ProviderWebhookProcessor::class));
    expect($live['record']->fresh()->status)->toBe(GenerationStatus::Processing)
        ->and($live['event']->fresh()->status)->toBe(ProviderEventStatus::Processing->value);

    DB::table('image_generation_provider_events')
        ->where('id', $live['event']->getKey())
        ->update(['updated_at' => now()->subSeconds(61)]);

    (new ProcessProviderWebhookEvent((string) $live['event']->getKey()))->handle(app(ProviderWebhookProcessor::class));
    expect($live['record']->fresh()->status)->toBe(GenerationStatus::Processing)
        ->and($live['event']->fresh()->status)->toBe(ProviderEventStatus::Processing->value);

    DB::table('image_generation_provider_events')
        ->where('id', $live['event']->getKey())
        ->update(['updated_at' => now()->subSeconds(ProcessProviderWebhookEvent::PROCESSING_LEASE_SECONDS + 1)]);

    (new ProcessProviderWebhookEvent((string) $live['event']->getKey()))->handle(app(ProviderWebhookProcessor::class));
    expect($live['record']->fresh()->status)->toBe(GenerationStatus::Failed)
        ->and($live['event']->fresh()->status)->toBe(ProviderEventStatus::Accepted->value);
});

it('no-ops when the fresh event provider does not match the locked attempt or request provider', function (): void {
    $eventMismatch = createWorkerWebhookSetup();
    DB::table('image_generation_provider_events')->where('id', $eventMismatch['event']->getKey())->update(['provider' => 'other']);

    (new ProcessProviderWebhookEvent((string) $eventMismatch['event']->getKey()))->handle(app(ProviderWebhookProcessor::class));
    expect($eventMismatch['record']->fresh()->status)->toBe(GenerationStatus::Processing)
        ->and($eventMismatch['event']->fresh()->status)->toBe(ProviderEventStatus::Queued->value);

    $requestMismatch = createWorkerWebhookSetup();
    DB::table('image_generation_requests')->where('id', $requestMismatch['record']->getKey())->update(['provider' => 'other']);

    (new ProcessProviderWebhookEvent((string) $requestMismatch['event']->getKey()))->handle(app(ProviderWebhookProcessor::class));
    expect($requestMismatch['record']->fresh()->status)->toBe(GenerationStatus::Processing)
        ->and($requestMismatch['event']->fresh()->status)->toBe(ProviderEventStatus::Queued->value);
});

it('does not second-process a redelivery while an active worker exceeds the old sixty second lease', function (): void {
    $job = new ProcessProviderWebhookEvent('ipe_01ARZ3NDEKTSV4RRFFQ69G5FAV');
    expect($job->timeout)->toBe(ProcessProviderWebhookEvent::TIMEOUT_SECONDS)
        ->and(ProcessProviderWebhookEvent::TIMEOUT_SECONDS)->toBe(180)
        ->and(ProcessProviderWebhookEvent::PROCESSING_LEASE_SECONDS)->toBeGreaterThan(ProcessProviderWebhookEvent::TIMEOUT_SECONDS)
        ->and(ProcessProviderWebhookEvent::PROCESSING_LEASE_SECONDS)->toBeGreaterThan(90);

    foreach ([61, 90, 93, 179] as $ageSeconds) {
        $setup = createWorkerWebhookSetup();
        DB::table('image_generation_provider_events')
            ->where('id', $setup['event']->getKey())
            ->update(['status' => ProviderEventStatus::Processing->value, 'updated_at' => now()->subSeconds($ageSeconds)]);

        (new ProcessProviderWebhookEvent((string) $setup['event']->getKey()))->handle(app(ProviderWebhookProcessor::class));

        expect($setup['record']->fresh()->status)->toBe(GenerationStatus::Processing)
            ->and($setup['event']->fresh()->status)->toBe(ProviderEventStatus::Processing->value)
            ->and(MediaBillingAggregate::query()->where('project_id', $setup['project']->getKey())->count())->toBe(0);
    }
});

it('recovers a dead worker only after the bounded processing lease expires', function (): void {
    $setup = createWorkerWebhookSetup();
    DB::table('image_generation_provider_events')
        ->where('id', $setup['event']->getKey())
        ->update(['status' => ProviderEventStatus::Processing->value, 'updated_at' => now()->subSeconds(ProcessProviderWebhookEvent::PROCESSING_LEASE_SECONDS)]);

    (new ProcessProviderWebhookEvent((string) $setup['event']->getKey()))->handle(app(ProviderWebhookProcessor::class));

    expect($setup['record']->fresh()->status)->toBe(GenerationStatus::Failed)
        ->and($setup['event']->fresh()->status)->toBe(ProviderEventStatus::Accepted->value);
});

it('converges cleanly when polling finalizes before the queued webhook worker runs', function (): void {
    $setup = createWorkerWebhookSetup();

    Http::fake([
        'api.replicate.com/*' => Http::response([
            'id' => 'job-worker',
            'status' => 'failed',
            'error' => 'poll failed first',
        ], 200),
    ]);

    $pollJob = new PollImageGenerationRequest((string) $setup['record']->getKey());
    $pollJob->handle(
        app(ProviderRegistry::class),
        app(ProviderDispatcher::class),
        app(StateTransitionService::class),
        app(ResultFinalizer::class),
        app(FallbackOrchestrator::class),
        app(ProviderEventRecorder::class),
    );

    expect($setup['record']->fresh()->status)->toBe(GenerationStatus::Failed);

    (new ProcessProviderWebhookEvent((string) $setup['event']->getKey()))->handle(app(ProviderWebhookProcessor::class));

    expect($setup['event']->fresh()->status)->toBe(ProviderEventStatus::IgnoredDuplicate->value);

    $aggregate = MediaBillingAggregate::query()
        ->where('project_id', $setup['project']->getKey())
        ->where('api_key_id', $setup['apiKey']->getKey())
        ->where('cost_category', 'image_generation')
        ->firstOrFail();

    expect($aggregate->unknown_observations)->toBe(1);
});

it('wraps unexpected processor errors in retryable MediaPipelineException without leaking payloads', function (): void {
    $setup = createWorkerWebhookSetup();
    $setup['attempt']->update(['model' => 'unknown/model']);

    expect(fn () => (new ProcessProviderWebhookEvent((string) $setup['event']->getKey()))->handle(app(ProviderWebhookProcessor::class)))
        ->toThrow(MediaPipelineException::class, 'The media generation pipeline is temporarily unavailable.');

    expect($setup['event']->fresh()->status)->toBe(ProviderEventStatus::FailedProcessing->value);
});
