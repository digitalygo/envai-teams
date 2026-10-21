<?php

declare(strict_types=1);

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Lifecycle\ResultFinalizer;
use Illuminate\Support\Facades\Event;

beforeEach(function (): void {
    Event::fake();
});

function createUsageRequestRecord(): ImageGenerationRequestRecord
{
    $record = ImageGenerationRequestRecord::factory()->make();
    $record->model = 'google/nano-banana-2';
    $record->webhook_url = 'https://example.com/webhook';
    $record->callback_token = 'usage-tracking';
    $record->provider = 'replicate';
    $record->status = GenerationStatus::Submitted;
    $record->submitted_at = now()->subSeconds(5);
    $record->expires_at = $record->created_at->copy()->addHours(2);
    $record->save();

    return $record;
}

function createUsageAttempt(
    ImageGenerationRequestRecord $record,
    int $attemptNumber,
    GenerationStatus $status,
    ?int $priceMicros = null,
    ?string $currency = 'USD',
): ImageGenerationAttemptRecord {
    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $record->getKey();
    $attempt->attempt_number = $attemptNumber;
    $attempt->provider = 'replicate';
    $attempt->model = 'replicate/google/nano-banana-2';
    $attempt->canonical_model = 'google/nano-banana-2';
    $attempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
    $attempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
    $attempt->callback_token = 'usage-token-'.$attemptNumber;
    $attempt->status = $status;
    $attempt->submitted_at = now()->subSeconds(5);
    $attempt->completed_at = now();
    $attempt->request_payload = [];
    $attempt->effective_payload = [];
    $attempt->price_amount_micros = $priceMicros;
    $attempt->price_currency = $currency;
    $attempt->save();

    return $attempt;
}

describe('ResultFinalizer usage aggregation', function (): void {
    it('aggregates usage and cost for a single priced succeeded attempt', function (): void {
        $record = createUsageRequestRecord();
        $attempt = createUsageAttempt($record, 1, GenerationStatus::Succeeded, 67_000, 'USD');
        $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

        $finalizer = app(ResultFinalizer::class);
        $result = $finalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $attempt->fresh() ?? $attempt);

        expect($result->status)->toBe(GenerationStatus::Succeeded);
        expect($result->usage)->toMatchArray([
            'schema_version' => 1,
            'attempts_total' => 1,
            'attempts_priced' => 1,
        ]);
        expect((float) $result->cost_usd)->toBe(0.067);
        expect($result->duration_ms)->toBeInt();
        expect($result->duration_ms)->toBeGreaterThan(4000);
    });

    it('sums prices of all attempts exactly once on fallback, including failed ones', function (): void {
        $record = createUsageRequestRecord();
        createUsageAttempt($record, 1, GenerationStatus::Failed, 25_000, 'USD');
        $succeededAttempt = createUsageAttempt($record, 2, GenerationStatus::Succeeded, 42_000, 'USD');
        $record->update(['current_attempt_id' => (string) $succeededAttempt->getKey()]);

        $finalizer = app(ResultFinalizer::class);
        $result = $finalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $succeededAttempt->fresh() ?? $succeededAttempt);

        expect($result->status)->toBe(GenerationStatus::Succeeded);
        expect($result->usage['attempts_total'])->toBe(2);
        expect($result->usage['attempts_priced'])->toBe(2);
        expect((float) $result->cost_usd)->toBe(0.067);
    });

    it('keeps cost_usd unchanged on duplicate finalization of a terminal request', function (): void {
        $record = createUsageRequestRecord();
        $attempt = createUsageAttempt($record, 1, GenerationStatus::Succeeded, 67_000, 'USD');
        $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

        $finalizer = app(ResultFinalizer::class);

        $first = $finalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $attempt->fresh() ?? $attempt);
        expect($first->status)->toBe(GenerationStatus::Succeeded);
        expect((float) $first->cost_usd)->toBe(0.067);
        expect($first->usage['attempts_total'])->toBe(1);

        $second = $finalizer->finalizeRequestFromAttempt($first->fresh() ?? $first, $attempt->fresh() ?? $attempt);
        expect($second->status)->toBe(GenerationStatus::Succeeded);
        expect((float) $second->cost_usd)->toBe(0.067);
        expect($second->usage['attempts_total'])->toBe(1);
    });

    it('leaves cost_usd null when priced attempts mix currencies', function (): void {
        $record = createUsageRequestRecord();
        createUsageAttempt($record, 1, GenerationStatus::Failed, 25_000, 'USD');
        $succeededAttempt = createUsageAttempt($record, 2, GenerationStatus::Succeeded, 42_000, 'EUR');
        $record->update(['current_attempt_id' => (string) $succeededAttempt->getKey()]);

        $finalizer = app(ResultFinalizer::class);
        $result = $finalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $succeededAttempt->fresh() ?? $succeededAttempt);

        expect($result->status)->toBe(GenerationStatus::Succeeded);
        expect($result->usage['attempts_total'])->toBe(2);
        expect($result->usage['attempts_priced'])->toBe(2);
        expect($result->cost_usd)->toBeNull();
    });

    it('records usage with attempts_priced zero and null cost when no attempt has a price', function (): void {
        $record = createUsageRequestRecord();
        $attempt = createUsageAttempt($record, 1, GenerationStatus::Succeeded);
        $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

        $finalizer = app(ResultFinalizer::class);
        $result = $finalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $attempt->fresh() ?? $attempt);

        expect($result->status)->toBe(GenerationStatus::Succeeded);
        expect($result->usage)->toMatchArray([
            'schema_version' => 1,
            'attempts_total' => 1,
            'attempts_priced' => 0,
        ]);
        expect($result->cost_usd)->toBeNull();
        expect($result->duration_ms)->toBeInt();
    });

    it('leaves duration_ms null when the request has no submitted_at', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'usage-no-submitted-at';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Submitted;
        $record->expires_at = $record->created_at->copy()->addHours(2);
        $record->save();

        $attempt = createUsageAttempt($record, 1, GenerationStatus::Succeeded, 67_000, 'USD');
        $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

        $finalizer = app(ResultFinalizer::class);
        $result = $finalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $attempt->fresh() ?? $attempt);

        expect($result->status)->toBe(GenerationStatus::Succeeded);
        expect($result->usage['attempts_total'])->toBe(1);
        expect((float) $result->cost_usd)->toBe(0.067);
        expect($result->duration_ms)->toBeNull();
    });
});
