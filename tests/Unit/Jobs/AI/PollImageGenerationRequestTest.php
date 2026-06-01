<?php

declare(strict_types=1);

use App\Jobs\AI\PollImageGenerationRequest;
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
