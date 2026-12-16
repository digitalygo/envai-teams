<?php

declare(strict_types=1);

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Providers\Replicate\Images\NanoBanana2;
use App\Services\AI\Providers\Replicate\ReplicateFailureClassifier;
use Illuminate\Support\Facades\Log;

describe('ReplicateFailureClassifier and normalizeFailure', function (): void {
    it('classifies observed Replicate E005 sensitive content failure without leaking raw provider text', function (): void {
        $rawError = 'Prediction failed: Async prediction failed: ModelError: The input or output was flagged as sensitive. Please try again with different inputs. (E005) (opaque-trace-id)';
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->save();

        Log::spy();

        $driver = app(NanoBanana2::class);
        $failure = $driver->normalizeFailure([
            'status' => 'failed',
            'error' => $rawError,
        ], $record);

        Log::shouldHaveReceived('warning', ['Replicate prediction failure', Mockery::on(function (array $context) use ($rawError): bool {
            $encoded = json_encode($context);

            return $encoded !== false
                && ! str_contains($encoded, 'Prediction failed')
                && ! str_contains($encoded, 'opaque-trace-id')
                && ! str_contains($encoded, 'flagged as sensitive')
                && ($context['error_hash'] ?? null) === hash('sha256', $rawError)
                && ($context['replicate_status'] ?? null) === 'failed';
        })]);

        expect($failure->code)->toBe('replicate_error');
        expect($failure->message)->toBe('Provider blocked the input or output as sensitive.');
        expect($failure->message)->not->toContain('Prediction failed');
        expect($failure->message)->not->toContain('opaque-trace-id');
        expect($failure->message)->not->toContain('E005');
        expect($failure->meta)->toBe([
            'replicate_status' => 'failed',
            'error_hash' => hash('sha256', $rawError),
            'error_type' => 'content_filter',
        ]);
    });

    it('classifies structured upstream E005 error codes', function (array $payload, string $expectedHashInput): void {
        $failure = ReplicateFailureClassifier::classify($payload);

        expect($failure->code)->toBe('replicate_error');
        expect($failure->message)->toBe('Provider blocked the input or output as sensitive.');
        expect($failure->meta['error_type'] ?? null)->toBe('content_filter');
        expect($failure->meta['error_hash'] ?? null)->toBe(hash('sha256', $expectedHashInput));
    })->with([
        'top-level error_code' => [
            ['status' => 'failed', 'error_code' => 'E005', 'error' => 'Model blocked request'],
            'Model blocked request',
        ],
        'top-level code' => [
            ['status' => 'failed', 'code' => 'e005', 'error' => 'Blocked'],
            'Blocked',
        ],
        'nested error object code' => [
            ['status' => 'failed', 'error' => ['code' => 'E005', 'message' => 'Sensitive content']],
            'Sensitive content',
        ],
        'nested error object error_code' => [
            ['status' => 'failed', 'error' => ['error_code' => 'E005', 'message' => 'Blocked by filter']],
            'Blocked by filter',
        ],
    ]);

    it('keeps generic classification for literal E005 mentions without recognized phrase or structured code', function (array $payload): void {
        $failure = ReplicateFailureClassifier::classify($payload);

        expect($failure->code)->toBe('replicate_error');
        expect($failure->message)->toBe('Image generation failed');
        expect($failure->meta)->not->toHaveKey('error_type');
    })->with([
        'bare E005' => [['status' => 'failed', 'error' => 'E005']],
        'prompt mentions E005' => [['status' => 'failed', 'error' => 'Invalid prompt: user wrote E005 in text']],
        'unknown failure with E005' => [['status' => 'failed', 'error' => 'Something failed (E005)']],
        'similar code E0050' => [['status' => 'failed', 'error' => 'The input or output was flagged as sensitive (E0050)']],
        'phrase without E005' => [['status' => 'failed', 'error' => 'The input or output was flagged as sensitive']],
        'unknown error' => [['status' => 'failed', 'error' => 'Out of memory on GPU']],
    ]);

    it('handles malformed, empty, and null error payloads safely', function (array $payload, mixed $expectedStatus, string $expectedHashInput): void {
        $failure = ReplicateFailureClassifier::classify($payload);

        expect($failure->code)->toBe('replicate_error');
        expect($failure->message)->toBe('Image generation failed');
        expect($failure->meta)->toBe([
            'replicate_status' => $expectedStatus,
            'error_hash' => hash('sha256', $expectedHashInput),
        ]);
    })->with([
        'empty payload' => [[], null, 'Unknown error'],
        'empty string error' => [['status' => 'failed', 'error' => ''], 'failed', ''],
        'whitespace string error' => [['status' => 'failed', 'error' => '   '], 'failed', '   '],
        'non-string scalar error' => [['status' => 'failed', 'error' => 12345], 'failed', 'failed'],
        'null error with canceled status' => [['status' => 'canceled', 'error' => null], 'canceled', 'canceled'],
    ]);
});
