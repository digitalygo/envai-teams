<?php

declare(strict_types=1);

use App\Models\ImageGenerationDeliveryEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\User;
use App\Services\AI\Enums\ClientWebhookDeliveryStatus;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\Media\Contracts\MediaKeyStore;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Storage;
use Illuminate\Testing\TestResponse;
use Tests\Support\InMemoryMediaKeyStore;
use Tests\Support\InteractsWithMediaTenancy;

uses(InteractsWithMediaTenancy::class);

beforeEach(function (): void {
    Http::fake(['https://example.com/webhook' => Http::response('', 204)]);
    Storage::fake('local');
    config()->set('envai.media.encryption_enabled', true);
    config()->set('filesystems.default', 'local');
    config()->set('envai.media.storage_prefix', 'media/v1/local');

    $this->keys = new InMemoryMediaKeyStore;
    app()->instance(MediaKeyStore::class, $this->keys);

    $this->user = User::factory()->create();
    $this->prepareMediaProject($this->user);
});

function generateFromUpload(ImageUploadRecord $upload): TestResponse
{
    return test()->postJson('/api/v1/images/generations', [
        'model' => 'prunaai/p-image-edit',
        'prompt' => 'Edit this image',
        'webhook_url' => 'https://example.com/webhook',
        'input_images' => [
            ['type' => 'upload_id', 'payload' => (string) $upload->getKey()],
        ],
    ]);
}

it('finalizes the generation when the provider rejects the initial submission', function (): void {
    Http::fake([
        'api.replicate.com/*' => Http::response(['error' => 'bad request'], 400),
    ]);

    $response = test()->postJson('/api/v1/images/uploads', [
        'file' => UploadedFile::fake()->image('rejected.png', 50, 50),
    ])->assertStatus(201);

    $upload = ImageUploadRecord::query()->findOrFail($response->json('data.id'));

    generateFromUpload($upload)->assertStatus(202);

    $record = ImageGenerationRequestRecord::query()->latest('created_at')->firstOrFail();

    expect($record->status)->toBe(GenerationStatus::Failed);
    expect($record->error_code)->not->toBeNull();
    $delivery = ImageGenerationDeliveryEvent::query()->where('request_id', $record->id)->firstOrFail();
    expect($delivery->status)->toBe(ClientWebhookDeliveryStatus::Delivered)
        ->and($delivery->response_status_code)->toBe(204);
});

it('finalizes the generation when the provider transport fails', function (): void {
    Http::fake([
        'api.replicate.com/*' => function (): void {
            throw new ConnectionException('connection refused');
        },
    ]);

    $response = test()->postJson('/api/v1/images/uploads', [
        'file' => UploadedFile::fake()->image('transport.png', 50, 50),
    ])->assertStatus(201);

    $upload = ImageUploadRecord::query()->findOrFail($response->json('data.id'));

    generateFromUpload($upload)->assertStatus(202);

    $record = ImageGenerationRequestRecord::query()->latest('created_at')->firstOrFail();

    expect($record->status)->toBe(GenerationStatus::Failed);
    expect($record->error_code)->not->toBeNull();
});

it('finalizes the generation as cancelled with a delivery obligation when the provider cancels the submission', function (): void {
    Http::fake([
        'api.replicate.com/*' => Http::response(['id' => 'pred-cancelled', 'status' => 'canceled'], 200),
    ]);

    $response = test()->postJson('/api/v1/images/uploads', [
        'file' => UploadedFile::fake()->image('cancelled.png', 50, 50),
    ])->assertStatus(201);

    $upload = ImageUploadRecord::query()->findOrFail($response->json('data.id'));

    generateFromUpload($upload)->assertStatus(202);

    $record = ImageGenerationRequestRecord::query()->latest('created_at')->firstOrFail();

    expect($record->status)->toBe(GenerationStatus::Cancelled);
    expect($record->completed_at)->not->toBeNull();
    expect(ImageGenerationDeliveryEvent::query()->where('request_id', (string) $record->getKey())->exists())->toBeTrue();
});

it('returns 422 when the staged content can no longer be read', function (): void {
    $response = test()->postJson('/api/v1/images/uploads', [
        'file' => UploadedFile::fake()->image('unreadable.png', 50, 50),
    ])->assertStatus(201);

    $upload = ImageUploadRecord::query()->findOrFail($response->json('data.id'));
    $this->keys->delete('upload:'.$upload->getKey());

    generateFromUpload($upload)->assertStatus(422);
    expect(ImageGenerationRequestRecord::query()->count())->toBe(0);
});
