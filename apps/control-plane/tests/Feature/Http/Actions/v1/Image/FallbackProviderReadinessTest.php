<?php

declare(strict_types=1);

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Lifecycle\FallbackOrchestrator;
use Illuminate\Support\Facades\Http;
use Tests\Support\InteractsWithMediaTenancy;

uses(InteractsWithMediaTenancy::class);

beforeEach(function (): void {
    $this->prepareMediaProject();
});

it('does not create or send a fallback attempt when the fallback provider is unconfigured', function (): void {
    Http::fake();
    config()->set('services.fal.api_key', null);

    $record = $this->newMediaGenerationRecord();
    $record->forceFill([
        'model' => 'google/nano-banana-2',
        'webhook_url' => 'https://example.test/image-ready',
        'provider' => 'replicate',
        'provider_driver' => 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver',
        'model_driver' => 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2',
        'allowed_providers' => ['replicate', 'fal'],
        'status' => GenerationStatus::Submitted,
        'submitted_at' => now(),
    ])->save();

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
    $failedAttempt->error_payload = ['code' => 'provider_5xx', 'message' => 'Provider server error occurred.'];
    $failedAttempt->request_payload = ['model' => 'google/nano-banana-2', 'prompt' => 'test', 'webhook_url' => 'https://example.test/image-ready'];
    $failedAttempt->effective_payload = ['prompt' => 'test'];
    $failedAttempt->save();

    $record->update(['current_attempt_id' => (string) $failedAttempt->getKey()]);

    $fallback = app(FallbackOrchestrator::class)->executeFallback($failedAttempt);

    expect($fallback)->toBeNull()
        ->and(ImageGenerationAttemptRecord::query()->where('request_id', (string) $record->getKey())->count())->toBe(1)
        ->and(ImageGenerationRequestRecord::query()->whereKey($record->getKey())->value('current_attempt_id'))->toBe((string) $failedAttempt->getKey());

    Http::assertNothingSent();
});
