<?php

declare(strict_types=1);

use App\Jobs\AI\PollImageGenerationRequest;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\GenerationStatus;
use Illuminate\Support\Facades\Bus;

it('is dispatchable via static dispatch method', function (): void {
    Bus::fake();

    $record = new ImageGenerationRequestRecord;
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

it('dispatch matches command invocation pattern', function (): void {
    Bus::fake();

    $id = 'igr_01ARZ3NDEKTSV4RRFFQ69G5FAV';

    PollImageGenerationRequest::dispatch($id);

    Bus::assertDispatched(PollImageGenerationRequest::class, function (PollImageGenerationRequest $job) use ($id): bool {
        return $job->requestId === $id;
    });
});
