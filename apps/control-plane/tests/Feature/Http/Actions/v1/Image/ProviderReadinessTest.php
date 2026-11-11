<?php

declare(strict_types=1);

use App\Jobs\AI\SubmitSynchronousImageGeneration;
use App\Models\BillingReservation;
use App\Models\ImageGenerationRequestRecord;
use Illuminate\Support\Facades\Bus;
use Illuminate\Support\Facades\Http;
use Tests\Support\InteractsWithMediaTenancy;

uses(InteractsWithMediaTenancy::class);

beforeEach(function (): void {
    Http::fake();
    config()->set('billing.enabled', true);
    $this->prepareMediaProject();
});

it('rejects an unconfigured primary provider before creating a generation or holding credit', function (): void {
    config()->set('services.openai.api_key', null);

    $response = $this->postJson('/api/v1/images/generations', [
        'model' => 'openai/gpt-image-2',
        'providers' => ['openai'],
        'prompt' => 'a private prompt that must not be logged',
        'webhook_url' => 'https://example.test/image-ready',
    ]);

    $response
        ->assertStatus(503)
        ->assertJsonPath('error.type', 'provider_configuration_error')
        ->assertJsonPath('error.code', 'provider_configuration_error')
        ->assertJsonPath('error.message', 'Image generation is temporarily unavailable because its provider is not configured.')
        ->assertJsonMissingPath('error.details');

    expect(ImageGenerationRequestRecord::query()->count())->toBe(0)
        ->and(BillingReservation::query()->count())->toBe(0);

    Http::assertNothingSent();
});

it('rejects the entire authorized chain when any fallback provider is unconfigured', function (): void {
    config()->set('services.replicate.api_token', null);

    $response = $this->postJson('/api/v1/images/generations', [
        'model' => 'google/nano-banana-2',
        'providers' => ['fal', 'replicate'],
        'prompt' => 'a private prompt that must not be logged',
        'webhook_url' => 'https://example.test/image-ready',
    ]);

    $response
        ->assertStatus(503)
        ->assertJsonPath('error.type', 'provider_configuration_error')
        ->assertJsonPath('error.code', 'provider_configuration_error');

    expect(ImageGenerationRequestRecord::query()->count())->toBe(0)
        ->and(BillingReservation::query()->count())->toBe(0);

    Http::assertNothingSent();
});

it('replays an accepted idempotent request before checking provider readiness again', function (): void {
    Bus::fake();
    config()->set('billing.enabled', false);

    $payload = [
        'model' => 'openai/gpt-image-2',
        'providers' => ['openai'],
        'prompt' => 'an idempotent prompt',
        'webhook_url' => 'https://example.test/image-ready',
    ];

    $first = $this->withHeaders(['Idempotency-Key' => 'provider-readiness-replay'])
        ->postJson('/api/v1/images/generations', $payload)
        ->assertStatus(202);

    config()->set('services.openai.api_key', null);

    $replay = $this->withHeaders(['Idempotency-Key' => 'provider-readiness-replay'])
        ->postJson('/api/v1/images/generations', $payload)
        ->assertStatus(202)
        ->assertJsonPath('data.id', $first->json('data.id'));

    expect($replay->json('data.id'))->toBe($first->json('data.id'))
        ->and(ImageGenerationRequestRecord::query()->count())->toBe(1);

    Bus::assertDispatchedTimes(SubmitSynchronousImageGeneration::class, 1);
    Http::assertNothingSent();
});
