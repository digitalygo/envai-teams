<?php

declare(strict_types=1);

use App\Events\AI\ImageGenerationFinalized;
use App\Jobs\AI\DeliverImageGenerationWebhook;
use App\Listeners\AI\QueueImageGenerationWebhook;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\GenerationStatus;
use Illuminate\Support\Facades\Bus;

function queuedWebhookRecord(): ImageGenerationRequestRecord
{
    return ImageGenerationRequestRecord::factory()->create([
        'model' => 'google/nano-banana-2',
        'webhook_url' => 'https://example.com/webhook',
        'callback_token' => '',
        'provider' => 'replicate',
        'status' => GenerationStatus::Succeeded,
        'submitted_at' => now(),
        'completed_at' => now(),
        'result_payload' => ['model' => 'google/nano-banana-2', 'images' => []],
    ]);
}

it('dispatches DeliverImageGenerationWebhook when ImageGenerationFinalized event fires', function (): void {
    Bus::fake();

    $record = queuedWebhookRecord();

    $event = new ImageGenerationFinalized(
        requestId: (string) $record->getKey(),
        status: GenerationStatus::Succeeded,
    );

    $listener = new QueueImageGenerationWebhook;
    $listener->handle($event);

    Bus::assertDispatched(DeliverImageGenerationWebhook::class, function (DeliverImageGenerationWebhook $job) use ($record): bool {
        return $job->requestId === (string) $record->getKey();
    });
});

it('dispatches only one job per event', function (): void {
    Bus::fake();

    $record = queuedWebhookRecord();

    $event = new ImageGenerationFinalized(
        requestId: (string) $record->getKey(),
        status: GenerationStatus::Succeeded,
    );

    (new QueueImageGenerationWebhook)->handle($event);

    Bus::assertDispatchedTimes(DeliverImageGenerationWebhook::class, 1);
});
