<?php

declare(strict_types=1);

use App\Jobs\AI\DeliverImageGenerationWebhook;
use App\Jobs\AI\PollImageGenerationRequest;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationDeliveryEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\ClientWebhookDeliveryStatus;
use App\Services\AI\Enums\GenerationStatus;
use Illuminate\Support\Facades\Artisan;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Queue;

function deliveryEventFor(ImageGenerationRequestRecord $record, ClientWebhookDeliveryStatus $status): ImageGenerationDeliveryEvent
{
    return ImageGenerationDeliveryEvent::query()->create([
        'request_id' => (string) $record->getKey(),
        'event_name' => 'image_generation_finalized',
        'target_url' => 'https://example.com/webhook',
        'payload' => [],
        'attempt_count' => 0,
        'status' => $status,
    ]);
}

it('redispatches pending deliveries for active generations', function (): void {
    Queue::fake();

    $record = ImageGenerationRequestRecord::factory()->expiringAt(now()->addHour())->create();
    deliveryEventFor($record, ClientWebhookDeliveryStatus::Pending);

    $this->artisan('envai:recover-image-generation-deliveries')->assertSuccessful();

    Queue::assertPushed(
        DeliverImageGenerationWebhook::class,
        fn (DeliverImageGenerationWebhook $job): bool => $job->requestId === (string) $record->getKey(),
    );
});

it('redispatches stale attempting deliveries', function (): void {
    Queue::fake();

    $record = ImageGenerationRequestRecord::factory()->expiringAt(now()->addHour())->create();
    $event = deliveryEventFor($record, ClientWebhookDeliveryStatus::Attempting);
    $event->update(['last_attempt_at' => now()->subMinutes(5)]);

    $this->artisan('envai:recover-image-generation-deliveries')->assertSuccessful();

    Queue::assertPushed(DeliverImageGenerationWebhook::class);
});

it('skips delivered deliveries and expired generations', function (): void {
    Queue::fake();

    $delivered = ImageGenerationRequestRecord::factory()->expiringAt(now()->addHour())->create();
    deliveryEventFor($delivered, ClientWebhookDeliveryStatus::Delivered);

    $expired = ImageGenerationRequestRecord::factory()->expiringAt(now()->subMinute())->create();
    deliveryEventFor($expired, ClientWebhookDeliveryStatus::Pending);

    $this->artisan('envai:recover-image-generation-deliveries')->assertSuccessful();

    Queue::assertNotPushed(DeliverImageGenerationWebhook::class);
});

it('selects only active generations and never prints the target or payload', function (): void {
    Queue::fake();

    $active = ImageGenerationRequestRecord::factory()->expiringAt(now()->addHour())->create();
    deliveryEventFor($active, ClientWebhookDeliveryStatus::Pending)
        ->forceFill([
            'target_url' => 'https://secret-target.example.com/hook',
            'payload' => ['prompt' => 'secret-prompt-marker'],
        ])
        ->save();

    $expired = ImageGenerationRequestRecord::factory()->expiringAt(now()->subMinute())->create();
    deliveryEventFor($expired, ClientWebhookDeliveryStatus::Pending)
        ->forceFill([
            'target_url' => 'https://expired-target.example.com/hook',
            'payload' => ['prompt' => 'expired-prompt-marker'],
        ])
        ->save();

    Artisan::call('envai:recover-image-generation-deliveries');

    $output = Artisan::output();

    expect($output)->not->toContain('secret-target.example.com')
        ->not->toContain('secret-prompt-marker')
        ->not->toContain('expired-target.example.com')
        ->not->toContain('expired-prompt-marker');

    Queue::assertPushed(
        DeliverImageGenerationWebhook::class,
        fn (DeliverImageGenerationWebhook $job): bool => $job->requestId === (string) $active->getKey(),
    );

    Queue::assertNotPushed(
        DeliverImageGenerationWebhook::class,
        fn (DeliverImageGenerationWebhook $job): bool => $job->requestId === (string) $expired->getKey(),
    );
});

it('redispatches the ids-only projection job for active terminal current attempts', function (): void {
    Queue::fake();

    $record = ImageGenerationRequestRecord::factory()->expiringAt(now()->addHour())->create();
    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $record->getKey();
    $attempt->attempt_number = 1;
    $attempt->provider = 'replicate';
    $attempt->model = 'google/nano-banana-2';
    $attempt->status = GenerationStatus::Succeeded;
    $attempt->save();
    $record->forceFill(['current_attempt_id' => (string) $attempt->getKey(), 'status' => GenerationStatus::Submitted])->save();

    $this->artisan('envai:recover-image-generation-deliveries')->assertSuccessful();

    Queue::assertPushed(
        PollImageGenerationRequest::class,
        fn (PollImageGenerationRequest $job): bool => $job->requestId === (string) $record->getKey(),
    );
});

it('recovers a cancelled terminal attempt onto its non-terminal parent with an obligation', function (): void {
    Http::fake(['https://example.com/webhook' => Http::response('', 204)]);

    $record = ImageGenerationRequestRecord::factory()->expiringAt(now()->addHour())->create();
    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $record->getKey();
    $attempt->attempt_number = 1;
    $attempt->provider = 'replicate';
    $attempt->model = 'google/nano-banana-2';
    $attempt->status = GenerationStatus::Cancelled;
    $attempt->completed_at = now();
    $attempt->save();
    $record->forceFill(['current_attempt_id' => (string) $attempt->getKey(), 'status' => GenerationStatus::Submitted])->save();

    $this->artisan('envai:recover-image-generation-deliveries')->assertSuccessful();

    expect($record->refresh()->status)->toBe(GenerationStatus::Cancelled);
    expect($record->completed_at)->not->toBeNull();
    expect(ImageGenerationDeliveryEvent::query()->where('request_id', (string) $record->getKey())->exists())->toBeTrue();
    $delivery = ImageGenerationDeliveryEvent::query()->where('request_id', (string) $record->getKey())->sole();
    expect($delivery->status)->toBe(ClientWebhookDeliveryStatus::Delivered);
    expect($delivery->response_status_code)->toBe(204);
});

it('completes a parent whose first projection failed once recovery runs', function (): void {
    Http::fake(['https://example.com/webhook' => Http::response('', 204)]);

    $record = ImageGenerationRequestRecord::factory()->expiringAt(now()->addHour())->create();
    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $record->getKey();
    $attempt->attempt_number = 1;
    $attempt->provider = 'replicate';
    $attempt->model = 'google/nano-banana-2';
    $attempt->status = GenerationStatus::Succeeded;
    $attempt->completed_at = now();
    $attempt->result_payload = ['model' => 'google/nano-banana-2', 'images' => []];
    $attempt->save();
    $record->forceFill(['current_attempt_id' => (string) $attempt->getKey(), 'status' => GenerationStatus::Submitted])->save();

    expect(ImageGenerationDeliveryEvent::query()->where('request_id', (string) $record->getKey())->exists())->toBeFalse();

    $this->artisan('envai:recover-image-generation-deliveries')->assertSuccessful();

    expect($record->refresh()->status)->toBe(GenerationStatus::Succeeded);
    expect(ImageGenerationDeliveryEvent::query()->where('request_id', (string) $record->getKey())->exists())->toBeTrue();
    $delivery = ImageGenerationDeliveryEvent::query()->where('request_id', (string) $record->getKey())->sole();
    expect($delivery->status)->toBe(ClientWebhookDeliveryStatus::Delivered);
    expect($delivery->response_status_code)->toBe(204);
});
