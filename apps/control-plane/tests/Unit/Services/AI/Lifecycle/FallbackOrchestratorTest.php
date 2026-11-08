<?php

declare(strict_types=1);

use App\Jobs\AI\SubmitSynchronousImageGeneration;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Lifecycle\FallbackOrchestrator;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Queue;

function makeFallbackRequest(): ImageGenerationRequestRecord
{
    $record = ImageGenerationRequestRecord::factory()->make();
    $record->model = 'google/nano-banana-2';
    $record->webhook_url = 'https://example.com/webhook';
    $record->provider = 'replicate';
    $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
    $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
    $record->allowed_providers = ['replicate', 'vertex'];
    $record->status = GenerationStatus::Submitted;
    $record->submitted_at = now();
    assignGenerationDeadline($record);
    $record->save();

    return $record;
}

function makeFailedFallbackAttempt(ImageGenerationRequestRecord $record): ImageGenerationAttemptRecord
{
    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $record->getKey();
    $attempt->attempt_number = 1;
    $attempt->provider = 'replicate';
    $attempt->model = 'replicate/google/nano-banana-2';
    $attempt->canonical_model = 'google/nano-banana-2';
    $attempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
    $attempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
    $attempt->callback_token = 'fallback-token';
    $attempt->status = GenerationStatus::Failed;
    $attempt->submitted_at = now();
    $attempt->completed_at = now();
    $attempt->error_code = 'provider_timeout';
    $attempt->error_payload = ['code' => 'provider_timeout', 'message' => 'Connection timed out'];
    $attempt->request_payload = [
        'model' => 'google/nano-banana-2',
        'prompt' => 'fallback test',
        'webhook_url' => 'https://example.com/webhook',
    ];
    $attempt->effective_payload = ['prompt' => 'fallback test'];
    $attempt->save();

    $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

    return $attempt;
}

describe('FallbackOrchestrator IDs-only dispatch', function (): void {
    it('creates the fallback attempt and dispatches the submit job with identifiers only', function (): void {
        Http::fake();
        Queue::fake();

        $record = makeFallbackRequest();
        $failedAttempt = makeFailedFallbackAttempt($record);

        $result = app(FallbackOrchestrator::class)->executeFallback($failedAttempt);

        expect($result)->not->toBeNull();
        expect($result->provider)->toBe('vertex');
        expect($result->status)->toBe(GenerationStatus::Accepted);
        expect($result->submitted_at)->toBeNull();

        Queue::assertPushed(
            SubmitSynchronousImageGeneration::class,
            fn (SubmitSynchronousImageGeneration $job): bool => $job->requestId === (string) $record->getKey()
                && $job->attemptId === (string) $result->getKey(),
        );

        Http::assertNothingSent();
    });

    it('does not dispatch when an enclosing transaction rolls back', function (): void {
        Http::fake();
        Queue::fake();

        $record = makeFallbackRequest();
        $failedAttempt = makeFailedFallbackAttempt($record);

        try {
            DB::transaction(function () use ($failedAttempt): void {
                app(FallbackOrchestrator::class)->executeFallback($failedAttempt);

                throw new RuntimeException('rollback');
            });
        } catch (RuntimeException) {
        }

        Queue::assertNothingPushed();

        expect(ImageGenerationAttemptRecord::query()->where('attempt_number', '>', 1)->count())->toBe(0);
        expect(ImageGenerationRequestRecord::query()->findOrFail($record->getKey())->current_attempt_id)
            ->toBe((string) $failedAttempt->getKey());
    });

    it('does not dispatch a fallback when the generation window is closed', function (): void {
        Http::fake();
        Queue::fake();

        $record = makeFallbackRequest();
        $failedAttempt = makeFailedFallbackAttempt($record);

        DB::table('image_generation_requests')
            ->where('id', (string) $record->getKey())
            ->delete();

        $result = app(FallbackOrchestrator::class)->executeFallback($failedAttempt);

        expect($result)->toBeNull();
        Queue::assertNothingPushed();
    });
});
