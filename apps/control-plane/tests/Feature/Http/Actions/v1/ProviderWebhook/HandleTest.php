<?php

declare(strict_types=1);

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationProviderEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Enums\ProviderEventStatus;
use Illuminate\Support\Facades\Http;

beforeEach(function (): void {
    Http::fake();
    config()->set('services.replicate.webhook_secret', null);
    app()->detectEnvironment(fn () => 'testing');
});

function makeTestRecordAndAttempt(string $callbackToken, string $providerJobId, bool $withProviderIds = true): array
{
    $record = new ImageGenerationRequestRecord;
    $record->model = 'google/nano-banana-2';
    $record->webhook_url = 'https://example.com/webhook';
    $record->provider = 'replicate';
    $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
    $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
    $record->status = GenerationStatus::Processing;
    $record->submitted_at = now();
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

describe('ProviderWebhook Handle action', function (): void {
    it('accepts webhook when callback token matches', function (): void {
        $setup = makeTestRecordAndAttempt('tok-consistent', 'job-matched');

        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-consistent',
            ['id' => 'job-matched', 'status' => 'processing'],
        );

        $response->assertStatus(200)
            ->assertJson(['status' => 'ok']);

        $event = ImageGenerationProviderEvent::query()
            ->where('request_id', $setup['record']->getKey())
            ->first();

        expect($event)->not->toBeNull();
        expect($event->status)->toBe(ProviderEventStatus::Accepted->value);
    });

    it('accepts webhook when callback token matches and record has no provider IDs yet', function (): void {
        $setup = makeTestRecordAndAttempt('tok-no-ids-yet', '', false);

        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-no-ids-yet',
            ['id' => 'job-new', 'status' => 'starting'],
        );

        $response->assertStatus(200)
            ->assertJson(['status' => 'ok']);
    });

    it('accepts unmatched webhook as orphan event', function (): void {
        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-mismatch-job',
            ['id' => 'job-different', 'status' => 'processing'],
        );

        $response->assertStatus(200)
            ->assertJson(['status' => 'ok']);

        $event = ImageGenerationProviderEvent::query()
            ->where('provider_event_id', 'job-different')
            ->orderByDesc('processed_at')
            ->first();

        expect($event)->not->toBeNull();
        expect($event->status)->toBe(ProviderEventStatus::Unmatched->value);
    });

    it('falls back to provider job ID lookup on attempt row', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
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
        expect($event->status)->toBe(ProviderEventStatus::Accepted->value);
    });
});
