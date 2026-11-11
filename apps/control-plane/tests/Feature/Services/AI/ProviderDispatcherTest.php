<?php

declare(strict_types=1);

use App\Models\BillingReservation;
use App\Models\BillingTransaction;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Exceptions\ProviderConfigurationException;
use App\Services\AI\ProviderDispatcher;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\Data\ReservationSource;
use Illuminate\Support\Facades\Config;
use Illuminate\Support\Facades\Http;
use Tests\Support\BillingFixtures;

uses(BillingFixtures::class);

beforeEach(function (): void {
    config()->set('billing.enabled', true);
    Config::set('services.openai.api_key', 'test-openai-key');
});

function dispatcherRecord(ImageGenerationRequestRecord $record): ImageGenerationRequestRecord
{
    $record->forceFill([
        'model' => 'openai/openai/gpt-image-2',
        'provider' => 'openai',
        'provider_driver' => 'App\\Services\\AI\\Providers\\OpenAI\\OpenAIProviderDriver',
        'model_driver' => 'App\\Services\\AI\\Providers\\OpenAI\\Images\\GptImage2',
        'allowed_providers' => ['openai'],
        'request_payload' => [
            'prompt' => 'a dispatcher test image',
            'webhook_url' => 'https://example.test/image-ready',
        ],
        'effective_payload' => [
            'prompt' => 'a dispatcher test image',
        ],
    ])->save();

    return $record;
}

function dispatcherRequest(): ImageGenerationRequestData
{
    return new ImageGenerationRequestData(
        model: 'openai/openai/gpt-image-2',
        prompt: 'a dispatcher test image',
        webhookUrl: 'https://example.test/image-ready',
        providers: ['openai'],
    );
}

it('denies provider submission before HTTP when the provider is not configured', function (): void {
    Config::set('services.openai.api_key', null);
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $record = dispatcherRecord($this->mediaRequest($project, $apiKey));

    Http::fake();

    try {
        app(ProviderDispatcher::class)->submitImage($record, dispatcherRequest());
    } catch (ProviderConfigurationException $exception) {
        expect($exception->provider)->toBe('openai')
            ->and($exception->issues)->toContain('missing_api_credential')
            ->and($exception->getMessage())->not->toContain('OPENAI_API_KEY');

        expect(BillingReservation::query()->count())->toBe(0);
        Http::assertNothingSent();

        return;
    }

    throw new RuntimeException('Expected a ProviderConfigurationException.');
});

it('denies provider submission before HTTP when billing is enabled without a reservation', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $record = dispatcherRecord($this->mediaRequest($project, $apiKey));

    Http::fake();

    $exception = $this->billingException(fn (): mixed => app(ProviderDispatcher::class)
        ->submitImage($record, dispatcherRequest()));

    expect($exception->errorCode)->toBe('billing_reservation_required')
        ->and($exception->status)->toBe(503)
        ->and(BillingReservation::query()->count())->toBe(0);

    Http::assertNothingSent();
});

it('submits to the provider with a held reservation and posts no consumption yet', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $record = dispatcherRecord($this->mediaRequest($project, $apiKey));

    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));
    $reservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, 'turn_dispatcher'),
        new ReservationSource('media_generation', (string) $record->getKey(), null, null, null),
        '0.003',
    );

    Http::fake([
        'api.openai.com/v1/images/generations' => Http::response([
            'created' => 1770000000,
            'data' => [
                ['b64_json' => base64_encode('dispatcher-provider-image')],
            ],
        ], 200),
    ]);

    $result = app(ProviderDispatcher::class)->submitImage($record, dispatcherRequest());

    expect($result->status)->toBe(GenerationStatus::Succeeded)
        ->and($result->meta['raw_response']['data'][0]['b64_json'])->toBe(base64_encode('dispatcher-provider-image'))
        ->and(BillingReservation::query()->whereKey($reservation->id)->value('status'))->toBe(BillingReservation::STATUS_HELD)
        ->and(BillingTransaction::query()->where('kind', 'consumption')->count())->toBe(0);

    Http::assertSentCount(1);
});
