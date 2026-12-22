<?php

declare(strict_types=1);

use App\Jobs\AI\ProcessProviderWebhookEvent;
use App\Models\ApiKey;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationProviderEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Models\Project;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Enums\ProviderEventStatus;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

beforeEach(function (): void {
    $this->originalQueueDefault = config('queue.default');
    $this->originalEncryptionEnabled = config('envai.media.encryption_enabled');
    config()->set('queue.default', 'database');
    config()->set('envai.media.encryption_enabled', false);
});

afterEach(function (): void {
    config()->set('queue.default', $this->originalQueueDefault ?? 'sync');
    config()->set('envai.media.encryption_enabled', $this->originalEncryptionEnabled ?? false);
});

function createRecoveryFixture(string $eventStatus, ?DateTimeInterface $eventUpdatedAt = null, ?DateTimeInterface $expiresAt = null, GenerationStatus $requestStatus = GenerationStatus::Processing, string $eventKind = 'webhook'): ImageGenerationProviderEvent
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
    $record->status = $requestStatus;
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
    $attempt->provider_job_id = 'job-'.Str::random(8);
    $attempt->status = $requestStatus->isTerminal() ? $requestStatus : GenerationStatus::Submitted;
    $attempt->submitted_at = now();
    $attempt->save();

    $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

    $event = ImageGenerationProviderEvent::query()->create([
        'request_id' => (string) $record->getKey(),
        'attempt_id' => (string) $attempt->getKey(),
        'provider' => 'replicate',
        'event_kind' => $eventKind,
        'payload_hash' => hash('sha256', Str::random(16)),
        'payload' => ['id' => $attempt->provider_job_id, 'status' => 'processing'],
        'status' => $eventStatus,
    ]);

    if ($eventUpdatedAt !== null) {
        DB::table('image_generation_provider_events')
            ->where('id', $event->getKey())
            ->update(['updated_at' => $eventUpdatedAt]);
    }

    return $event->refresh();
}

it('recovers failed, stale queued, and stale processing webhook events within the active window', function (): void {
    $failed = createRecoveryFixture(ProviderEventStatus::FailedProcessing->value);
    $staleQueued = createRecoveryFixture(ProviderEventStatus::Queued->value, now()->subSeconds(ProcessProviderWebhookEvent::PROCESSING_LEASE_SECONDS + 1));
    $staleProcessing = createRecoveryFixture(ProviderEventStatus::Processing->value, now()->subSeconds(ProcessProviderWebhookEvent::PROCESSING_LEASE_SECONDS + 1));

    $freshQueued = createRecoveryFixture(ProviderEventStatus::Queued->value, now());
    $liveProcessing = createRecoveryFixture(ProviderEventStatus::Processing->value, now()->subSeconds(93));
    $expired = createRecoveryFixture(ProviderEventStatus::FailedProcessing->value, now()->subMinutes(5), now()->subSecond());
    $terminal = createRecoveryFixture(ProviderEventStatus::FailedProcessing->value, now()->subMinutes(5), now()->addHour(), GenerationStatus::Succeeded);
    $nonWebhook = createRecoveryFixture(ProviderEventStatus::FailedProcessing->value, now()->subMinutes(5), now()->addHour(), GenerationStatus::Processing, 'polling');

    expect(DB::table('jobs')->count())->toBe(0);

    $this->artisan('envai:recover-provider-webhook-events')->assertExitCode(0);

    $jobs = DB::table('jobs')->get();
    $dispatchedPayloads = $jobs->pluck('payload')->implode("\n");

    expect($jobs)->toHaveCount(3)
        ->and($dispatchedPayloads)->toContain((string) $failed->getKey())
        ->and($dispatchedPayloads)->toContain((string) $staleQueued->getKey())
        ->and($dispatchedPayloads)->toContain((string) $staleProcessing->getKey())
        ->and($dispatchedPayloads)->not->toContain((string) $freshQueued->getKey())
        ->and($dispatchedPayloads)->not->toContain((string) $liveProcessing->getKey())
        ->and($dispatchedPayloads)->not->toContain((string) $expired->getKey())
        ->and($dispatchedPayloads)->not->toContain((string) $terminal->getKey())
        ->and($dispatchedPayloads)->not->toContain((string) $nonWebhook->getKey());
});

it('dispatches the oldest 50 eligible events and recovers event 51 after the first batch is claimed', function (): void {
    $newest = now()->subSeconds(ProcessProviderWebhookEvent::PROCESSING_LEASE_SECONDS + 1);
    $eventIds = [];
    for ($offset = 0; $offset < 51; $offset++) {
        $eventIds[] = createRecoveryFixture(ProviderEventStatus::Queued->value, $newest->copy()->subSeconds($offset))->getKey();
    }

    $deferredId = array_shift($eventIds);
    $firstBatch = array_reverse($eventIds);
    expect(DB::table('jobs')->count())->toBe(0);

    $this->artisan('envai:recover-provider-webhook-events')->assertExitCode(0);

    $payloads = DB::table('jobs')->orderBy('id')->pluck('payload');
    expect($payloads)->toHaveCount(50);
    foreach ($firstBatch as $index => $eventId) {
        expect($payloads[$index])->toContain($eventId)->not->toContain($deferredId);
    }

    expect(ImageGenerationProviderEvent::query()->whereKey($deferredId)->firstOrFail()->status)
        ->toBe(ProviderEventStatus::Queued->value);

    ImageGenerationProviderEvent::query()->whereKey($firstBatch)->update([
        'status' => ProviderEventStatus::Processing->value,
        'updated_at' => now(),
    ]);

    $this->artisan('envai:recover-provider-webhook-events')->assertExitCode(0);

    $jobs = DB::table('jobs')->orderBy('id')->pluck('payload');
    expect($jobs)->toHaveCount(51)
        ->and($jobs->last())->toContain($deferredId);
});

it('fails when queue connection is not durable', function (): void {
    config()->set('queue.default', 'sync');

    expect(ProcessProviderWebhookEvent::hasDurableQueue())->toBeFalse();

    $this->artisan('envai:recover-provider-webhook-events')
        ->expectsOutput('async_queue_required')
        ->assertExitCode(1);
});
