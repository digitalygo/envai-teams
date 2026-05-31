<?php

declare(strict_types=1);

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

describe('ProviderWebhook Handle action', function (): void {
    it('accepts webhook when callback token matches and provider IDs are consistent', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'tok-consistent';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $record->provider_job_id = 'job-matched';
        $record->provider_request_id = 'job-matched';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $record->save();

        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-consistent',
            ['id' => 'job-matched', 'status' => 'processing'],
        );

        $response->assertStatus(200)
            ->assertJson(['status' => 'ok']);

        $event = ImageGenerationProviderEvent::query()
            ->where('request_id', $record->getKey())
            ->first();

        expect($event)->not->toBeNull();
        expect($event->status)->toBe(ProviderEventStatus::Accepted->value);
    });

    it('accepts webhook when callback token matches and record has no provider IDs yet', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'tok-no-ids-yet';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $record->provider_job_id = null;
        $record->provider_request_id = null;
        $record->status = GenerationStatus::Submitted;
        $record->save();

        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-no-ids-yet',
            ['id' => 'job-new', 'status' => 'starting'],
        );

        $response->assertStatus(200)
            ->assertJson(['status' => 'ok']);
    });

    it('rejects webhook when callback token matches but provider job ID mismatches', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'tok-mismatch-job';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $record->provider_job_id = 'job-real';
        $record->provider_request_id = 'job-real';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $record->save();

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

    it('rejects webhook when callback token matches but provider request ID mismatches', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'tok-mismatch-req';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $record->provider_job_id = null;
        $record->provider_request_id = 'req-real';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $record->save();

        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-mismatch-req',
            ['id' => 'req-different', 'status' => 'processing'],
        );

        $response->assertStatus(200)
            ->assertJson(['status' => 'ok']);

        $event = ImageGenerationProviderEvent::query()
            ->where('provider_event_id', 'req-different')
            ->orderByDesc('processed_at')
            ->first();

        expect($event)->not->toBeNull();
        expect($event->status)->toBe(ProviderEventStatus::Unmatched->value);
    });

    it('falls back to provider job ID lookup when callback token is empty', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $record->provider_job_id = 'job-direct';
        $record->provider_request_id = 'job-direct';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $record->save();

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
