<?php

declare(strict_types=1);

use App\Exceptions\MediaPipelineException;
use App\Jobs\AI\ProcessProviderWebhookEvent;
use App\Models\ApiKey;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationProviderEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Models\MediaBillingAggregate;
use App\Models\Project;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Enums\ProviderEventStatus;
use App\Services\Media\Contracts\MediaKeyStore;
use App\Services\Media\Exceptions\MediaKeyIntegrityException;
use App\Services\Media\Exceptions\MediaKeyNotFoundException;
use App\Services\Media\Exceptions\MediaKeyStoreException;
use Illuminate\Database\Events\QueryExecuted;
use Illuminate\Database\Events\TransactionRolledBack;
use Illuminate\Queue\QueueManager;
use Illuminate\Support\Facades\Artisan;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\Facades\Exceptions;
use Illuminate\Support\Facades\Http;
use Tests\Support\InMemoryMediaKeyStore;

beforeEach(function (): void {
    Http::fake();
    $this->originalQueueDefault = config('queue.default');
    $this->originalEncryptionEnabled = config('envai.media.encryption_enabled');
    config()->set('services.replicate.webhook_secret', null);
    config()->set('queue.default', 'database');
    app()->detectEnvironment(fn () => 'testing');
});

afterEach(function (): void {
    config()->set('queue.default', $this->originalQueueDefault ?? 'sync');
    config()->set('envai.media.encryption_enabled', $this->originalEncryptionEnabled ?? false);
});

function makeTestRecordAndAttempt(string $callbackToken, string $providerJobId, bool $withProviderIds = true, ?DateTimeInterface $expiresAt = null, ?InMemoryMediaKeyStore $keys = null): array
{
    $project = Project::factory()->create();
    $apiKey = ApiKey::factory()->for($project)->create();
    $record = new ImageGenerationRequestRecord;
    if ($keys !== null) {
        app()->instance(MediaKeyStore::class, $keys);
        config()->set('envai.media.encryption_enabled', true);
        $record->id = $record->newUniqueId();
        $keys->put('generation:'.$record->id, random_bytes(32), now()->addHours(2));
    }
    $record->project_id = (string) $project->getKey();
    $record->api_key_id = (string) $apiKey->getKey();
    $record->model = 'google/nano-banana-2';
    $record->webhook_url = 'https://example.com/webhook';
    $record->provider = 'replicate';
    $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
    $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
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
    $attempt->callback_token = $callbackToken;
    $attempt->provider_job_id = $providerJobId;
    $attempt->provider_request_id = $withProviderIds ? $providerJobId : null;
    $attempt->status = GenerationStatus::Submitted;
    $attempt->submitted_at = now();
    $attempt->save();

    $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

    return ['record' => $record, 'attempt' => $attempt];
}

function runNextQueuedWebhookJob(): int
{
    return Artisan::call('queue:work', [
        'connection' => 'database',
        '--once' => true,
        '--tries' => 1,
    ]);
}

describe('ProviderWebhook Handle action', function (): void {
    it('acknowledges and queues identifiers-only job before running worker processing', function (): void {
        $setup = makeTestRecordAndAttempt('tok-consistent', 'job-matched');

        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-consistent',
            ['id' => 'job-matched', 'status' => 'processing', 'secret_marker' => 'do-not-queue-payload'],
        );

        $response->assertStatus(200)
            ->assertJson(['status' => 'ok']);

        $event = ImageGenerationProviderEvent::query()
            ->where('request_id', $setup['record']->getKey())
            ->first();

        expect($event)->not->toBeNull();
        expect($event->status)->toBe(ProviderEventStatus::Queued->value);
        expect($setup['attempt']->fresh()->last_webhook_at)->toBeNull();

        $queuedJob = DB::table('jobs')->first();
        expect($queuedJob)->not->toBeNull();
        expect((string) $queuedJob->payload)->toContain((string) $event->getKey());
        expect((string) $queuedJob->payload)->not->toContain('do-not-queue-payload');
        expect((string) $queuedJob->payload)->not->toContain('job-matched');

        runNextQueuedWebhookJob();

        expect($event->refresh()->status)->toBe(ProviderEventStatus::Accepted->value);
        expect($setup['attempt']->fresh()->last_webhook_at)->not->toBeNull();
    });

    it('accepts webhook when callback token matches and record has no provider IDs yet', function (): void {
        $setup = makeTestRecordAndAttempt('tok-no-ids-yet', '', false);

        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-no-ids-yet',
            ['id' => 'job-new', 'status' => 'starting'],
        );

        $response->assertStatus(200)
            ->assertJson(['status' => 'ok']);

        $event = ImageGenerationProviderEvent::query()
            ->where('request_id', $setup['record']->getKey())
            ->first();

        expect($event)->not->toBeNull();
        expect($event->status)->toBe(ProviderEventStatus::Queued->value);
    });

    it('does not download or finalize during HTTP callback acknowledgement', function (): void {
        $setup = makeTestRecordAndAttempt('tok-no-download', 'job-no-download');

        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-no-download',
            [
                'id' => 'job-no-download',
                'status' => 'succeeded',
                'output' => ['https://replicate.delivery/pbxt/example.png'],
            ],
        );

        $response->assertStatus(200)->assertJson(['status' => 'ok']);
        Http::assertNothingSent();
        expect($setup['record']->fresh()->status)->toBe(GenerationStatus::Processing);
        expect($setup['attempt']->fresh()->status)->toBe(GenerationStatus::Submitted);
    });

    it('ignores a webhook for a superseded attempt', function (): void {
        $setup = makeTestRecordAndAttempt('tok-superseded', 'job-superseded');

        $setup['attempt']->update(['superseded_at' => now()]);

        $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-superseded',
            ['id' => 'job-superseded', 'status' => 'processing'],
        )->assertStatus(200)->assertJson(['status' => 'ok']);

        expect(ImageGenerationProviderEvent::query()->count())->toBe(0);
        expect(DB::table('jobs')->count())->toBe(0);
    });

    it('ignores a webhook for a terminal attempt', function (): void {
        $setup = makeTestRecordAndAttempt('tok-terminal', 'job-terminal');

        $setup['attempt']->update(['status' => GenerationStatus::Succeeded->value]);

        $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-terminal',
            ['id' => 'job-terminal', 'status' => 'processing'],
        )->assertStatus(200)->assertJson(['status' => 'ok']);

        expect(ImageGenerationProviderEvent::query()->count())->toBe(0);
        expect(DB::table('jobs')->count())->toBe(0);
    });

    it('ignores a webhook when the request points at another current attempt', function (): void {
        $setup = makeTestRecordAndAttempt('tok-noncurrent', 'job-noncurrent');

        $setup['record']->update(['current_attempt_id' => 'iga_01ARZ3NDEKTSV4RRFFQ69G5FAV']);

        $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-noncurrent',
            ['id' => 'job-noncurrent', 'status' => 'processing'],
        )->assertStatus(200)->assertJson(['status' => 'ok']);

        expect(ImageGenerationProviderEvent::query()->count())->toBe(0);
        expect(DB::table('jobs')->count())->toBe(0);
    });

    it('acknowledges an unmatched webhook with 200 and persists nothing', function (): void {
        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-mismatch-job',
            ['id' => 'job-different', 'status' => 'processing'],
        );

        $response->assertStatus(200)
            ->assertJson(['status' => 'ok']);

        expect(ImageGenerationProviderEvent::query()->count())->toBe(0);
        expect(DB::table('jobs')->count())->toBe(0);
    });

    it('rejects a callback whose token matches but provider ids do not', function (): void {
        makeTestRecordAndAttempt('tok-mismatch-ids', 'job-real');

        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-mismatch-ids',
            ['id' => 'job-other', 'status' => 'processing'],
        );

        $response->assertStatus(200)->assertJson(['status' => 'ok']);
        expect(ImageGenerationProviderEvent::query()->count())->toBe(0);
        expect(DB::table('jobs')->count())->toBe(0);
    });

    it('acknowledges a webhook for an expired generation without persisting', function (): void {
        makeTestRecordAndAttempt('tok-expired', 'job-expired', true, now()->subMinute());

        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-expired',
            ['id' => 'job-expired', 'status' => 'processing'],
        );

        $response->assertStatus(200)->assertJson(['status' => 'ok']);
        expect(ImageGenerationProviderEvent::query()->count())->toBe(0);
        expect(DB::table('jobs')->count())->toBe(0);
    });

    it('finalizes a matched terminal failure webhook asynchronously', function (): void {
        $setup = makeTestRecordAndAttempt('tok-fail', 'job-fail');

        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-fail',
            ['id' => 'job-fail', 'status' => 'failed', 'error' => 'boom'],
        );

        $response->assertStatus(200)->assertJson(['status' => 'ok']);
        expect($setup['record']->refresh()->status)->toBe(GenerationStatus::Processing);
        expect(ImageGenerationProviderEvent::query()->count())->toBe(1);
        expect(DB::table('jobs')->count())->toBe(1);

        runNextQueuedWebhookJob();

        expect($setup['record']->refresh()->status)->toBe(GenerationStatus::Failed);
        expect(ImageGenerationProviderEvent::query()->firstOrFail()->status)->toBe(ProviderEventStatus::Accepted->value);
    });

    it('does not double count a duplicate terminal callback', function (): void {
        $setup = makeTestRecordAndAttempt('tok-duplicate-terminal', 'job-duplicate-terminal');
        $url = '/api/v1/webhooks/providers/replicate?callback_token=tok-duplicate-terminal';
        $payload = ['id' => 'job-duplicate-terminal', 'status' => 'failed', 'error' => 'provider failure'];

        $this->postJson($url, $payload)->assertOk();
        runNextQueuedWebhookJob();

        $aggregate = MediaBillingAggregate::query()
            ->where('project_id', $setup['record']->project_id)
            ->where('api_key_id', $setup['record']->api_key_id)
            ->where('cost_category', 'image_generation')
            ->firstOrFail();

        $this->postJson($url, $payload)->assertOk();
        expect(DB::table('jobs')->where('payload', 'like', '%ProcessProviderWebhookEvent%')->count())->toBe(0);

        $aggregate->refresh();

        expect($aggregate->unknown_observations)->toBe(1)
            ->and($aggregate->priced_observations)->toBe(0)
            ->and($aggregate->priced_total)->toBe('0.000000000000')
            ->and(array_keys($aggregate->getAttributes()))->toContain('project_id', 'api_key_id', 'admission_day', 'currency', 'cost_category')
            ->and(array_keys($aggregate->getAttributes()))->not->toContain('generation_id', 'request_id', 'attempt_id', 'provider_id');
    });

    it('reconciles an already-paid success after key revocation and keeps duplicate callback accounting stable', function (): void {
        $setup = makeTestRecordAndAttempt('tok-revoked-success', 'job-revoked-success');
        ApiKey::query()->whereKey($setup['record']->api_key_id)->update(['revoked_at' => now()]);
        $url = '/api/v1/webhooks/providers/replicate?callback_token=tok-revoked-success';
        $payload = ['id' => 'job-revoked-success', 'status' => 'succeeded', 'output' => []];

        $this->postJson($url, $payload)->assertOk();
        runNextQueuedWebhookJob();

        expect($setup['record']->fresh()->status)->toBe(GenerationStatus::Succeeded);

        $aggregate = MediaBillingAggregate::query()
            ->where('project_id', $setup['record']->project_id)
            ->where('api_key_id', $setup['record']->api_key_id)
            ->where('cost_category', 'image_generation')
            ->firstOrFail();
        $before = $aggregate->getAttributes();

        $this->postJson($url, $payload)->assertOk();
        expect(DB::table('jobs')->where('payload', 'like', '%ProcessProviderWebhookEvent%')->count())->toBe(0);

        expect($aggregate->fresh()->getAttributes())->toBe($before)
            ->and($aggregate->priced_observations + $aggregate->unknown_observations)->toBe(1);
    });

    it('falls back to provider job ID lookup on attempt row', function (): void {
        $project = Project::factory()->create();
        $apiKey = ApiKey::factory()->for($project)->create();
        $record = new ImageGenerationRequestRecord;
        $record->project_id = (string) $project->getKey();
        $record->api_key_id = (string) $apiKey->getKey();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        assignGenerationDeadline($record);
        $record->save();

        $attempt = new ImageGenerationAttemptRecord;
        $attempt->request_id = (string) $record->getKey();
        $attempt->attempt_number = 1;
        $attempt->provider = 'replicate';
        $attempt->model = 'replicate/google/nano-banana-2';
        $attempt->canonical_model = 'google/nano-banana-2';
        $attempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $attempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $attempt->callback_token = '';
        $attempt->provider_job_id = 'job-direct';
        $attempt->provider_request_id = 'job-direct';
        $attempt->status = GenerationStatus::Submitted;
        $attempt->submitted_at = now();
        $attempt->save();

        $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate',
            ['id' => 'job-direct', 'status' => 'processing'],
        );

        $response->assertStatus(200)
            ->assertJson(['status' => 'ok']);

        $event = ImageGenerationProviderEvent::query()
            ->where('request_id', $record->getKey())
            ->first();

        expect($event)->not->toBeNull();
        expect($event->status)->toBe(ProviderEventStatus::Queued->value);

        runNextQueuedWebhookJob();

        expect($event->refresh()->status)->toBe(ProviderEventStatus::Accepted->value);
    });

    it('rejects webhook when secret is configured and signature headers are missing', function (): void {
        config()->set('services.replicate.webhook_secret', 'whsec_test-secret');

        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-signed',
            ['id' => 'job-signed', 'status' => 'processing'],
        );

        $response->assertStatus(401)
            ->assertJson([
                'error' => [
                    'type' => 'provider_error',
                    'message' => 'Missing Replicate webhook signature headers.',
                ],
            ]);
    });

    it('rejects webhooks for providers that do not support them', function (): void {
        $response = $this->postJson(
            '/api/v1/webhooks/providers/openai',
            ['id' => 'job-openai', 'status' => 'processing'],
        );

        $response->assertStatus(405)
            ->assertJson([
                'error' => [
                    'type' => 'provider_error',
                    'message' => 'OpenAI provider does not support webhooks.',
                ],
            ]);
    });

    it('rejects webhooks for unknown providers', function (): void {
        $response = $this->postJson(
            '/api/v1/webhooks/providers/nonexistent',
            ['id' => 'job-unknown', 'status' => 'processing'],
        );

        $response->assertStatus(422)
            ->assertJson([
                'error' => [
                    'type' => 'validation_error',
                    'details' => [
                        'model' => ['Unknown or unsupported model.'],
                    ],
                ],
            ]);
    });

    it('drops a duplicate webhook and still returns ok', function (): void {
        $setup = makeTestRecordAndAttempt('tok-dup', 'job-dup');

        $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-dup',
            ['id' => 'job-dup', 'status' => 'processing'],
        )->assertStatus(200)
            ->assertJson(['status' => 'ok']);

        runNextQueuedWebhookJob();

        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-dup',
            ['id' => 'job-dup', 'status' => 'processing'],
        );

        $response->assertStatus(200)
            ->assertJson(['status' => 'ok']);

        expect(DB::table('jobs')->count())->toBe(0);

        $events = ImageGenerationProviderEvent::query()
            ->where('request_id', $setup['record']->getKey())
            ->get();

        expect($events)->toHaveCount(1);
        expect($events->last()->status)->toBe(ProviderEventStatus::Accepted->value);
    });

    it('does not enqueue a second job for a duplicate webhook while queued or under a live lease', function (): void {
        $setup = makeTestRecordAndAttempt('tok-live-dup', 'job-live-dup');
        $url = '/api/v1/webhooks/providers/replicate?callback_token=tok-live-dup';
        $payload = ['id' => 'job-live-dup', 'status' => 'processing'];

        $this->postJson($url, $payload)->assertOk();
        expect(DB::table('jobs')->count())->toBe(1);

        $this->postJson($url, $payload)->assertOk();
        expect(DB::table('jobs')->count())->toBe(1);

        $event = ImageGenerationProviderEvent::query()->where('request_id', $setup['record']->getKey())->firstOrFail();
        DB::table('image_generation_provider_events')
            ->where('id', $event->getKey())
            ->update(['status' => ProviderEventStatus::Processing->value, 'updated_at' => now()]);

        $this->postJson($url, $payload)->assertOk();
        expect(DB::table('jobs')->count())->toBe(1);

        DB::table('image_generation_provider_events')
            ->where('id', $event->getKey())
            ->update(['updated_at' => now()->subSeconds(93)]);

        $this->postJson($url, $payload)->assertOk();
        expect(DB::table('jobs')->count())->toBe(1);
    });

    it('applies one uniform throttle to matched and unknown callbacks', function (): void {
        makeTestRecordAndAttempt('tok-throttle', 'job-throttle');

        for ($i = 0; $i < 60; $i++) {
            $this->postJson(
                '/api/v1/webhooks/providers/replicate?callback_token=tok-throttle',
                ['id' => 'job-throttle', 'status' => 'processing'],
            )->assertStatus(200);
        }

        for ($i = 0; $i < 60; $i++) {
            $this->postJson(
                '/api/v1/webhooks/providers/replicate?callback_token=unknown-'.$i,
                ['id' => 'unknown-'.$i, 'status' => 'processing'],
            )->assertStatus(200);
        }

        $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-throttle',
            ['id' => 'job-throttle', 'status' => 'processing'],
        )->assertStatus(429);
    });

    it('refuses synchronous fallback when queue connection is non-durable', function (): void {
        $setup = makeTestRecordAndAttempt('tok-sync-refused', 'job-sync-refused');
        config()->set('queue.default', 'sync');

        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-sync-refused',
            ['id' => 'job-sync-refused', 'status' => 'failed', 'error' => 'boom'],
        );

        $response->assertStatus(500);
        expect($setup['record']->fresh()->status)->toBe(GenerationStatus::Processing);
        expect(ImageGenerationProviderEvent::query()->where('request_id', $setup['record']->getKey())->count())->toBe(0);
    });

    it('leaves a recoverable event on queue dispatch failure and recovers via command', function (): void {
        $setup = makeTestRecordAndAttempt('tok-dispatch-fail', 'job-dispatch-fail');

        $realQueue = app('queue');
        $failingQueue = Mockery::mock(QueueManager::class);
        $failingQueue->shouldReceive('connection')->with('database')->andThrow(new RuntimeException('Queue unavailable'));
        app()->instance('queue', $failingQueue);

        try {
            $this->postJson(
                '/api/v1/webhooks/providers/replicate?callback_token=tok-dispatch-fail',
                ['id' => 'job-dispatch-fail', 'status' => 'failed', 'error' => 'boom'],
            )->assertStatus(500);
        } finally {
            app()->instance('queue', $realQueue);
        }

        $event = ImageGenerationProviderEvent::query()
            ->where('request_id', $setup['record']->getKey())
            ->firstOrFail();

        expect($event->status)->toBe(ProviderEventStatus::FailedProcessing->value);
        expect(DB::table('jobs')->count())->toBe(0);

        $this->artisan('envai:recover-provider-webhook-events')->assertExitCode(0);
        expect(DB::table('jobs')->count())->toBe(1);

        runNextQueuedWebhookJob();

        expect($event->refresh()->status)->toBe(ProviderEventStatus::Accepted->value);
        expect($setup['record']->fresh()->status)->toBe(GenerationStatus::Failed);
    });

    it('does not clobber a worker-claimed processing event when retry dispatch throws after commit', function (): void {
        $setup = makeTestRecordAndAttempt('tok-dispatch-claim-race', 'job-dispatch-claim-race');
        $url = '/api/v1/webhooks/providers/replicate?callback_token=tok-dispatch-claim-race';
        $payload = ['id' => 'job-dispatch-claim-race', 'status' => 'processing'];

        $this->postJson($url, $payload)->assertOk();
        expect(DB::table('jobs')->count())->toBe(1);

        $event = ImageGenerationProviderEvent::query()
            ->where('request_id', $setup['record']->getKey())
            ->firstOrFail();

        DB::table('image_generation_provider_events')
            ->where('id', $event->getKey())
            ->update([
                'status' => ProviderEventStatus::FailedProcessing->value,
                'updated_at' => now()->subSeconds(ProcessProviderWebhookEvent::PROCESSING_LEASE_SECONDS + 1),
            ]);

        $realQueue = app('queue');
        $claimedAt = null;
        $suspended = false;
        $listenerActive = true;
        $transitionCount = 0;

        $workerFiber = new Fiber(static fn (): int => runNextQueuedWebhookJob());

        DB::listen(static function (QueryExecuted $query) use (&$listenerActive, &$suspended, &$claimedAt, &$transitionCount, $workerFiber, $event): void {
            if (! $listenerActive) {
                return;
            }

            if (str_contains($query->sql, 'image_generation_attempts') && str_starts_with(ltrim($query->sql), 'update')) {
                $transitionCount++;
            }

            if ($suspended || Fiber::getCurrent() !== $workerFiber) {
                return;
            }

            if (DB::transactionLevel() === 1 && str_contains($query->sql, 'image_generation_requests') && str_starts_with(ltrim($query->sql), 'select')) {
                $current = ImageGenerationProviderEvent::query()->find($event->getKey());
                if ($current !== null && $current->status === ProviderEventStatus::Processing->value) {
                    $claimedAt = $current->updated_at;
                    $suspended = true;
                    Fiber::suspend();
                }
            }
        });

        $racingQueue = Mockery::mock(QueueManager::class);
        $racingQueue->shouldReceive('connection')
            ->with('database')
            ->once()
            ->andReturnUsing(static function () use ($workerFiber, $realQueue): never {
                app()->instance('queue', $realQueue);
                $workerFiber->start();

                throw new RuntimeException('Queue unavailable');
            });
        app()->instance('queue', $racingQueue);

        try {
            $this->postJson($url, $payload)->assertStatus(500);

            expect($suspended)->toBeTrue()
                ->and($claimedAt)->not->toBeNull();

            $duringProcessing = $event->refresh();
            expect($duringProcessing->status)->toBe(ProviderEventStatus::Processing->value)
                ->and($duringProcessing->updated_at?->equalTo($claimedAt))->toBeTrue();

            app()->instance('queue', $realQueue);

            $workerFiber->resume();
            expect($workerFiber->getReturn())->toBe(0);

            expect($event->refresh()->status)->toBe(ProviderEventStatus::Accepted->value)
                ->and($setup['attempt']->fresh()->last_webhook_at)->not->toBeNull()
                ->and($transitionCount)->toBe(1);

            $this->artisan('envai:recover-provider-webhook-events')->assertExitCode(0);
            expect(DB::table('jobs')->count())->toBe(0)
                ->and($transitionCount)->toBe(1);
        } finally {
            $listenerActive = false;
            app()->instance('queue', $realQueue);
        }
    });

    it('acknowledges without dispatch when the database clock reaches the deadline after commit', function (): void {
        $deadline = now()->addHours(2)->startOfSecond();
        $setup = makeTestRecordAndAttempt('tok-deadline', 'job-deadline', expiresAt: $deadline);
        ImageGenerationProviderEvent::created(static function () use ($deadline): void {
            DB::afterCommit(static function () use ($deadline): void {
                DB::statement(sprintf(
                    <<<'SQL'
                    create function public.clock_timestamp() returns timestamptz language sql immutable as $body$ select timestamptz '%s' $body$
                    SQL,
                    $deadline->toIso8601String(),
                ));
                DB::statement('set local search_path = public, pg_catalog');
            });
        });

        $this->postJson('/api/v1/webhooks/providers/replicate?callback_token=tok-deadline', [
            'id' => 'job-deadline', 'status' => 'processing',
        ])->assertOk()->assertExactJson(['status' => 'ok']);

        expect(ImageGenerationProviderEvent::query()->sole()->status)->toBe(ProviderEventStatus::Queued->value)
            ->and($setup['record']->fresh()->expires_at->equalTo($deadline))->toBeTrue()
            ->and(DB::table('jobs')->count())->toBe(0);
    });

    it('keeps a recoverable event when the after-commit deadline check fails', function (): void {
        makeTestRecordAndAttempt('tok-recheck', 'job-recheck');
        $url = '/api/v1/webhooks/providers/replicate?callback_token=tok-recheck';
        $payload = ['id' => 'job-recheck', 'status' => 'processing'];
        $level = DB::transactionLevel();
        $pending = true;
        DB::connection()->beforeExecuting(static function (string $sql) use ($level, &$pending): void {
            if ($pending && DB::transactionLevel() === $level && str_contains($sql, 'expires_at > clock_timestamp()')) {
                $pending = false;

                throw new RuntimeException('deadline check unavailable');
            }
        });

        $this->postJson($url, $payload)->assertStatus(500)->assertExactJson([
            'error' => ['type' => 'server_error', 'message' => 'An unexpected error occurred.'],
        ]);
        expect($pending)->toBeFalse()
            ->and(DB::table('jobs')->count())->toBe(0);
        $this->postJson($url, $payload)->assertOk()->assertExactJson(['status' => 'ok']);
        $event = ImageGenerationProviderEvent::query()->sole();
        expect($event->status)->toBe(ProviderEventStatus::Queued->value)
            ->and(DB::table('jobs')->count())->toBe(0);

        $event->updated_at = now()->subSeconds(ProcessProviderWebhookEvent::PROCESSING_LEASE_SECONDS);
        $event->save();
        $this->artisan('envai:recover-provider-webhook-events')->assertExitCode(0);
        expect(DB::table('jobs')->count())->toBe(1);
    });

    it('does not enqueue a job when the transaction rolls back', function (): void {
        makeTestRecordAndAttempt('tok-rollback', 'job-rollback');

        DB::beginTransaction();
        try {
            $this->postJson(
                '/api/v1/webhooks/providers/replicate?callback_token=tok-rollback',
                ['id' => 'job-rollback', 'status' => 'processing'],
            )->assertStatus(200);
        } finally {
            DB::rollBack();
        }

        expect(DB::table('jobs')->count())->toBe(0);
        expect(ImageGenerationProviderEvent::query()->count())->toBe(0);
    });
});

describe('ProviderWebhook durable acknowledgement', function (): void {
    it('retries a correlation or persistence fault without exposing diagnostic details', function (string $stage): void {
        makeTestRecordAndAttempt('tok-fault', 'job-fault');
        $url = '/api/v1/webhooks/providers/replicate?callback_token=tok-fault';
        $payload = ['id' => 'job-fault', 'status' => 'processing', 'body_marker' => 'private-body'];
        $pending = true;
        DB::connection()->beforeExecuting(static function (string $sql) use ($stage, &$pending): void {
            if ($pending && str_contains($sql, $stage)) {
                $pending = false;

                throw new RuntimeException('private-diagnostic');
            }
        });
        Exceptions::fake();

        $this->postJson($url, $payload)->assertStatus(500)->assertExactJson([
            'error' => ['type' => 'server_error', 'message' => 'An unexpected error occurred.'],
        ]);
        Exceptions::assertReported(static fn (MediaPipelineException $error): bool => $error->getPrevious() === null
            && $error->getMessage() === MediaPipelineException::retryable()->getMessage());
        expect($pending)->toBeFalse()
            ->and(ImageGenerationProviderEvent::query()->count())->toBe(0)
            ->and(DB::table('jobs')->count())->toBe(0);

        $this->postJson($url, $payload)->assertOk()->assertExactJson(['status' => 'ok']);
        $this->postJson($url, $payload)->assertOk()->assertExactJson(['status' => 'ok']);
        expect(ImageGenerationProviderEvent::query()->count())->toBe(1)
            ->and(DB::table('jobs')->count())->toBe(1);
    })->with(['callback_token_lookup', 'insert into "image_generation_provider_events"']);

    it('distinguishes missing keys from faults at correlation, hashing and event encryption', function (string $stage, string $failure): void {
        $keys = new class extends InMemoryMediaKeyStore
        {
            public ?Throwable $fault = null;

            public int $readsBeforeFault = 0;

            public function get(string $keyId): string
            {
                if ($this->fault !== null && $this->readsBeforeFault-- === 0) {
                    throw $this->fault;
                }

                return parent::get($keyId);
            }
        };
        $setup = makeTestRecordAndAttempt('tok-keystore', 'job-keystore', keys: $keys);
        $keyId = 'generation:'.$setup['record']->getKey();
        $expiry = $keys->expiry($keyId);
        $url = '/api/v1/webhooks/providers/replicate'.($stage === 'match' ? '?callback_token=tok-keystore' : '');
        $payload = ['id' => 'job-keystore', 'status' => 'processing', 'body_marker' => 'private-body'];
        $keys->fault = new $failure('private-diagnostic');
        $keys->readsBeforeFault = $stage === 'write' ? 1 : 0;
        Exceptions::fake();

        $response = $this->postJson($url, $payload);
        expect($keys->readsBeforeFault)->toBe(-1)
            ->and(ImageGenerationProviderEvent::query()->count())->toBe(0)
            ->and(DB::table('jobs')->count())->toBe(0);
        if ($failure === MediaKeyNotFoundException::class) {
            $response->assertOk()->assertExactJson(['status' => 'ok']);
            Exceptions::assertNothingReported();

            return;
        }

        $response->assertStatus(500)->assertExactJson([
            'error' => ['type' => 'server_error', 'message' => 'An unexpected error occurred.'],
        ]);
        Exceptions::assertReported(static fn (MediaPipelineException $error): bool => $error->getPrevious() === null
            && $error->getMessage() === MediaPipelineException::retryable()->getMessage());
        $keys->fault = null;
        $this->postJson($url, $payload)->assertOk()->assertExactJson(['status' => 'ok']);
        $this->postJson($url, $payload)->assertOk()->assertExactJson(['status' => 'ok']);
        expect(ImageGenerationProviderEvent::query()->count())->toBe(1)
            ->and(DB::table('jobs')->count())->toBe(1)
            ->and($keys->expiry($keyId))->toBe($expiry);
    })->with(['match', 'hash', 'write'])->with([MediaKeyNotFoundException::class, MediaKeyStoreException::class, MediaKeyIntegrityException::class]);

    it('does not need a key to ignore an expired or mismatched callback', function (bool $expired): void {
        $keys = new class extends InMemoryMediaKeyStore
        {
            public bool $unavailable = false;

            public function get(string $keyId): string
            {
                if ($this->unavailable) {
                    throw new MediaKeyStoreException('private-diagnostic');
                }

                return parent::get($keyId);
            }
        };
        makeTestRecordAndAttempt('tok-ignored', 'job-ignored', expiresAt: $expired ? now()->subMinute() : null, keys: $keys);
        $keys->unavailable = true;
        $this->postJson('/api/v1/webhooks/providers/replicate?callback_token=tok-ignored', [
            'id' => $expired ? 'job-ignored' : 'different-job', 'status' => 'processing',
        ])->assertOk()->assertExactJson(['status' => 'ok']);
        expect(ImageGenerationProviderEvent::query()->count())->toBe(0)
            ->and(DB::table('jobs')->count())->toBe(0);
    })->with([true, false]);

    it('checks request and attempt eligibility again after correlation', function (string $change): void {
        $setup = makeTestRecordAndAttempt('tok-race', 'job-race');
        $pending = true;
        DB::listen(static function (QueryExecuted $query) use ($change, $setup, &$pending): void {
            if (! $pending || ! str_contains($query->sql, 'callback_token_lookup')) {
                return;
            }

            $pending = false;
            match ($change) {
                'terminal request' => $setup['record']->update(['status' => GenerationStatus::Succeeded]),
                'terminal attempt' => $setup['attempt']->update(['status' => GenerationStatus::Failed]),
                'superseded' => $setup['attempt']->update(['superseded_at' => now()]),
                'noncurrent' => $setup['record']->update(['current_attempt_id' => null]),
                'mismatched' => $setup['attempt']->update(['provider_job_id' => 'other-job']),
            };
        });

        $this->postJson('/api/v1/webhooks/providers/replicate?callback_token=tok-race', [
            'id' => 'job-race', 'status' => 'processing',
        ])->assertOk()->assertExactJson(['status' => 'ok']);
        expect($pending)->toBeFalse()
            ->and(ImageGenerationProviderEvent::query()->count())->toBe(0)
            ->and(DB::table('jobs')->count())->toBe(0);
    })->with(['terminal request', 'terminal attempt', 'superseded', 'noncurrent', 'mismatched']);

    it('acknowledges an insert conflict only for a durable duplicate or an inactive attempt', function (string $outcome): void {
        $setup = makeTestRecordAndAttempt('tok-conflict', 'job-conflict');
        $url = '/api/v1/webhooks/providers/replicate?callback_token=tok-conflict';
        $payload = ['id' => 'job-conflict', 'status' => 'processing'];
        $this->postJson($url, ['id' => 'job-conflict', 'status' => 'starting'])->assertOk();
        $other = ImageGenerationProviderEvent::query()->sole();
        $pending = true;
        $winner = null;
        ImageGenerationProviderEvent::creating(static function (ImageGenerationProviderEvent $event) use (&$pending, &$winner, $other): void {
            if ($pending) {
                $pending = false;
                $winner = clone $event;
                $event->id = $other->getKey();
            }
        });
        Event::listen(TransactionRolledBack::class, static function () use (&$winner, $outcome, $setup): void {
            if ($winner === null) {
                return;
            }

            $event = $winner;
            $winner = null;
            if ($outcome === 'duplicate') {
                $event->save();
            } elseif ($outcome === 'superseded') {
                $setup['attempt']->update(['superseded_at' => now()]);
            }
        });

        $response = $this->postJson($url, $payload);
        expect($pending)->toBeFalse()
            ->and(DB::table('jobs')->count())->toBe(1)
            ->and(ImageGenerationProviderEvent::query()->count())->toBe($outcome === 'duplicate' ? 2 : 1);
        if ($outcome === 'unrelated') {
            $response->assertStatus(500)->assertExactJson([
                'error' => ['type' => 'server_error', 'message' => 'An unexpected error occurred.'],
            ]);
            $this->postJson($url, $payload)->assertOk();
            expect(ImageGenerationProviderEvent::query()->count())->toBe(2)
                ->and(DB::table('jobs')->count())->toBe(2);

            return;
        }

        $response->assertOk()->assertExactJson(['status' => 'ok']);
    })->with(['duplicate', 'superseded', 'unrelated']);

    it('requires a successful save before acknowledging and dispatching', function (): void {
        makeTestRecordAndAttempt('tok-save', 'job-save');
        $url = '/api/v1/webhooks/providers/replicate?callback_token=tok-save';
        $payload = ['id' => 'job-save', 'status' => 'processing'];
        $cancel = true;
        ImageGenerationProviderEvent::creating(static function () use (&$cancel): ?bool {
            return $cancel ? false : null;
        });

        $this->postJson($url, $payload)->assertStatus(500);
        expect(ImageGenerationProviderEvent::query()->count())->toBe(0)
            ->and(DB::table('jobs')->count())->toBe(0);
        $cancel = false;
        $this->postJson($url, $payload)->assertOk();
        expect(ImageGenerationProviderEvent::query()->count())->toBe(1)
            ->and(DB::table('jobs')->count())->toBe(1);
    });

    it('still acknowledges a durable duplicate if the queue becomes unavailable', function (): void {
        makeTestRecordAndAttempt('tok-durable', 'job-durable');
        $url = '/api/v1/webhooks/providers/replicate?callback_token=tok-durable';
        $payload = ['id' => 'job-durable', 'status' => 'processing'];
        $this->postJson($url, $payload)->assertOk();
        config()->set('queue.default', 'sync');
        $this->postJson($url, $payload)->assertOk()->assertExactJson(['status' => 'ok']);
        expect(ImageGenerationProviderEvent::query()->count())->toBe(1)
            ->and(DB::table('jobs')->count())->toBe(1);
    });
});

describe('ProviderWebhook event lifecycle', function (): void {
    it('acknowledges and processes an encrypted payload with the generation key factory without leaking body or nonce to the queue', function (): void {
        $keyStore = new InMemoryMediaKeyStore;
        app()->instance(MediaKeyStore::class, $keyStore);
        config()->set('envai.media.encryption_enabled', true);

        $project = Project::factory()->create();
        $apiKey = ApiKey::factory()->for($project)->create();
        $requestId = (new ImageGenerationRequestRecord)->newUniqueId();
        $keyStore->put('generation:'.$requestId, random_bytes(32), now()->addHours(2));

        $record = new ImageGenerationRequestRecord;
        $record->id = $requestId;
        $record->project_id = (string) $project->getKey();
        $record->api_key_id = (string) $apiKey->getKey();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        assignGenerationDeadline($record);
        $record->save();

        $attempt = new ImageGenerationAttemptRecord;
        $attempt->request_id = $requestId;
        $attempt->attempt_number = 1;
        $attempt->provider = 'replicate';
        $attempt->model = 'replicate/google/nano-banana-2';
        $attempt->canonical_model = 'google/nano-banana-2';
        $attempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $attempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $attempt->callback_token = 'tok-encrypted-ack';
        $attempt->provider_job_id = 'job-encrypted-ack';
        $attempt->provider_request_id = 'job-encrypted-ack';
        $attempt->status = GenerationStatus::Submitted;
        $attempt->submitted_at = now();
        $attempt->save();

        $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

        $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-encrypted-ack',
            ['id' => 'job-encrypted-ack', 'status' => 'processing', 'body_marker' => 'encrypted-ack-body-marker'],
        )->assertStatus(200)->assertJson(['status' => 'ok']);

        $event = ImageGenerationProviderEvent::query()->where('request_id', $requestId)->firstOrFail();
        $rawPayload = (string) DB::table('image_generation_provider_events')->where('id', $event->getKey())->value('payload');
        $queuedPayload = (string) DB::table('jobs')->firstOrFail()->payload;

        expect($event->status)->toBe(ProviderEventStatus::Queued->value)
            ->and($rawPayload)->not->toContain('encrypted-ack-body-marker')
            ->and($rawPayload)->not->toContain('job-encrypted-ack')
            ->and($queuedPayload)->toContain((string) $event->getKey())
            ->and($queuedPayload)->not->toContain('encrypted-ack-body-marker')
            ->and($queuedPayload)->not->toContain('job-encrypted-ack')
            ->and($event->fresh()->payload['body_marker'])->toBe('encrypted-ack-body-marker');

        runNextQueuedWebhookJob();

        expect($event->refresh()->status)->toBe(ProviderEventStatus::Accepted->value)
            ->and($attempt->fresh()->last_webhook_at)->not->toBeNull()
            ->and((string) DB::table('image_generation_provider_events')->where('id', $event->getKey())->value('payload'))->not->toContain('encrypted-ack-body-marker');
    });

    it('fails closed without recording when the generation key is missing', function (): void {
        $setup = makeTestRecordAndAttempt('tok-keyless', 'job-keyless');

        app()->instance(MediaKeyStore::class, new InMemoryMediaKeyStore);
        config()->set('envai.media.encryption_enabled', true);

        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-keyless',
            ['id' => 'job-keyless', 'status' => 'processing'],
        );

        $response->assertStatus(200);

        expect(ImageGenerationProviderEvent::query()->where('request_id', $setup['record']->getKey())->count())->toBe(0);
        expect(DB::table('jobs')->count())->toBe(0);
    });

    it('marks a live processing error as failed-processing and permits a retry with the same payload', function (): void {
        $setup = makeTestRecordAndAttempt('tok-retry', 'job-retry');

        DB::table('image_generation_attempts')
            ->where('id', (string) $setup['attempt']->getKey())
            ->update(['model' => 'unknown/model']);

        $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-retry',
            ['id' => 'job-retry', 'status' => 'processing'],
        )->assertStatus(200);

        runNextQueuedWebhookJob();

        $event = ImageGenerationProviderEvent::query()->where('request_id', $setup['record']->getKey())->firstOrFail();
        expect($event->status)->toBe(ProviderEventStatus::FailedProcessing->value);

        DB::table('image_generation_attempts')
            ->where('id', (string) $setup['attempt']->getKey())
            ->update(['model' => 'replicate/google/nano-banana-2']);

        $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-retry',
            ['id' => 'job-retry', 'status' => 'processing'],
        )->assertStatus(200);

        runNextQueuedWebhookJob();

        expect($event->refresh()->status)->toBe(ProviderEventStatus::Accepted->value);
        expect(ImageGenerationProviderEvent::query()->where('request_id', $setup['record']->getKey())->count())->toBe(1);
    });

    it('retries a stale processing event instead of treating it as a live duplicate', function (): void {
        $setup = makeTestRecordAndAttempt('tok-stale', 'job-stale');

        $payload = ['id' => 'job-stale', 'status' => 'processing'];

        $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-stale',
            $payload,
        )->assertStatus(200);

        runNextQueuedWebhookJob();

        $event = ImageGenerationProviderEvent::query()->where('request_id', $setup['record']->getKey())->firstOrFail();

        DB::table('image_generation_provider_events')->where('id', $event->getKey())->update([
            'status' => ProviderEventStatus::Processing->value,
            'processed_at' => null,
            'updated_at' => now()->subSeconds(ProcessProviderWebhookEvent::PROCESSING_LEASE_SECONDS + 1),
        ]);

        $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-stale',
            $payload,
        )->assertStatus(200);

        runNextQueuedWebhookJob();

        expect($event->refresh()->status)->toBe(ProviderEventStatus::Accepted->value);
        expect(ImageGenerationProviderEvent::query()->where('request_id', $setup['record']->getKey())->count())->toBe(1);
    });
});
