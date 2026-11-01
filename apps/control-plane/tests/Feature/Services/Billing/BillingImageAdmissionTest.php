<?php

declare(strict_types=1);

use App\Models\BillingNotice;
use App\Models\ImageGenerationRequestRecord;
use App\Services\Media\Contracts\MediaKeyStore;
use Illuminate\Support\Facades\Config;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Storage;
use Tests\Support\InMemoryMediaKeyStore;
use Tests\Support\InteractsWithMediaTenancy;

uses(InteractsWithMediaTenancy::class);

beforeEach(function (): void {
    config()->set('billing.enabled', true);
    Http::fake();
    $this->prepareMediaProject();
});

it('refuses image provider dispatch before creating a generation when wallet admission fails', function (): void {
    $this->postJson('/api/v1/images/generations', [
        'model' => 'openai/gpt-image-2',
        'providers' => ['openai'],
        'prompt' => 'a private image prompt',
        'webhook_url' => 'https://example.test/image-ready',
    ])
        ->assertStatus(402)
        ->assertJsonPath('error.type', 'billing_error')
        ->assertJsonPath('error.code', 'billing_wallet_insufficient')
        ->assertJsonPath('error.details.notice.type', 'billing.credit_exhausted')
        ->assertJsonMissingPath('error.details.notice.available');

    expect(ImageGenerationRequestRecord::query()->count())->toBe(0)
        ->and(BillingNotice::query()->count())->toBe(1);

    Http::assertNothingSent();
});

it('removes the staged generation key when wallet admission is denied', function (): void {
    config()->set('envai.media.encryption_enabled', true);
    config()->set('filesystems.default', 'local');

    $keys = new InMemoryMediaKeyStore;
    app()->instance(MediaKeyStore::class, $keys);

    $this->postJson('/api/v1/images/generations', [
        'model' => 'openai/gpt-image-2',
        'providers' => ['openai'],
        'prompt' => 'a private image prompt',
        'webhook_url' => 'https://example.test/image-ready',
    ])
        ->assertStatus(402)
        ->assertJsonPath('error.code', 'billing_wallet_insufficient');

    expect($keys->keyIds())->toBe([])
        ->and(ImageGenerationRequestRecord::query()->count())->toBe(0);

    Http::assertNothingSent();
});

it('keeps the upstream provider path when billing is disabled', function (): void {
    config()->set('billing.enabled', false);
    config()->set('filesystems.default', 'local');
    Config::set('services.openai.api_key', 'test-openai-key');
    Storage::fake('local');

    Http::fake([
        'api.openai.com/v1/images/generations' => Http::response([
            'created' => 1770000000,
            'data' => [
                ['b64_json' => base64_encode('legacy-billing-disabled-image')],
            ],
        ], 200),
    ]);

    $this->postJson('/api/v1/images/generations', [
        'model' => 'openai/gpt-image-2',
        'providers' => ['openai'],
        'prompt' => 'a legacy image prompt',
        'webhook_url' => 'https://example.test/image-ready',
    ])
        ->assertStatus(202)
        ->assertJsonPath('data.model', 'openai/gpt-image-2');

    expect(ImageGenerationRequestRecord::query()->count())->toBe(1);

    Http::assertSentCount(1);
});
