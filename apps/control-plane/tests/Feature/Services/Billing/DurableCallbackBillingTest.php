<?php

declare(strict_types=1);

use App\Jobs\AI\ProcessProviderWebhookEvent;
use App\Models\BillingReservation;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationProviderEvent;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Enums\ProviderEventStatus;
use App\Services\AI\Helpers\ProviderEventRecorder;
use App\Services\AI\Lifecycle\ProviderWebhookProcessor;
use App\Services\AI\Providers\BlackForestLabs\Images\Flux2Pro;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\Data\ReservationSource;
use App\Services\Billing\FallbackBillingPolicy;
use App\Services\Billing\MediaChargeAttestation;
use App\Services\Media\MediaBillingAggregateService;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Str;
use Tests\Support\BillingFixtures;
use Tests\Support\InteractsWithMediaTenancy;

uses(BillingFixtures::class, InteractsWithMediaTenancy::class);

beforeEach(function (): void {
    config(['billing.enabled' => true, 'envai.media.encryption_enabled' => false]);
    Http::preventStrayRequests();
    Queue::fake();
    $company = $this->billingCompany();
    [$project, $key, $workspace] = $this->billingProject($company, $this->billingAdmin($company));
    $this->ledger = app(BillingLedger::class);
    $this->ledger->creditTopup($this->verifiedTopup($company, '1.00'));
    $this->companyId = $company->getKey();
    $this->generation = $this->mediaRequest($project, $key);
    $this->hold = $this->ledger->reserve(
        $this->billingContext($company, $project, $key, $workspace, 'turn_'.Str::ulid()),
        new ReservationSource('media_generation', $this->generation->getKey(), null, null, null),
        '0.20',
    );
    $this->attempt = $this->mediaAttempt($this->generation, null, null);
    $this->attempt->update([
        'provider' => Flux2Pro::provider(),
        'model' => Flux2Pro::model(),
        'canonical_model' => Flux2Pro::canonicalModel(),
        'model_driver' => Flux2Pro::class,
        'provider_job_id' => 'job-a',
    ]);
    $this->generation->update([
        'current_attempt_id' => $this->attempt->getKey(),
        'provider' => Flux2Pro::provider(),
        'model' => Flux2Pro::model(),
        'status' => GenerationStatus::Succeeded,
        'price_breakdown' => [FallbackBillingPolicy::POLICY_KEY => FallbackBillingPolicy::initialPin()],
    ]);
    $this->recorder = app(ProviderEventRecorder::class);
    $this->ready = ['status' => 'Ready', 'result' => ['sample' => 'https://delivery.bfl.ai/synthetic.png']];
});

afterEach(function (): void {
    Http::assertNothingSent();
});

function durableBillingCallback(ImageGenerationAttemptRecord $attempt, array $payload, string $job = 'job-a'): ImageGenerationProviderEvent
{
    app(ProviderEventRecorder::class)->recordWebhook(
        $attempt->request_id, $attempt->getKey(), $attempt->provider, null, $job, $payload, ProviderEventStatus::Queued,
    );

    return ImageGenerationProviderEvent::query()->where('attempt_id', $attempt->getKey())
        ->where('event_kind', 'webhook')->orderByDesc('id')->firstOrFail();
}

it('debits a single exact verified price and keeps the original attempt unchanged', function (?int $micros, ?string $source, ?string $poll, string $cost, string $expected): void {
    $this->attempt->update(['price_amount_micros' => $micros, 'price_currency' => $micros === null ? null : 'USD', 'price_source' => $source]);
    if ($poll !== null) {
        $this->recorder->recordPolling($this->generation->id, $this->attempt->id, $this->attempt->provider, null, 'job-a', $this->ready + ['cost' => $poll]);
    }
    durableBillingCallback($this->attempt, $this->ready + ['cost' => $cost]);
    durableBillingCallback($this->attempt, $this->ready + ['cost' => $cost, 'currency' => 'USD']);
    durableBillingCallback($this->attempt, $this->ready + ['cost' => '20'], 'job-b');
    durableBillingCallback($this->attempt, ['status' => 'Processing', 'cost' => '25']);
    app(MediaBillingAggregateService::class)->reconcile($this->generation);
    $posted = BillingReservation::findOrFail($this->hold->id);
    expect($posted->status)->toBe(BillingReservation::STATUS_SETTLED)
        ->and($posted->settled_amount)->toBe($expected)
        ->and($posted->source_currency)->toBe('USD')
        ->and($this->generation->fresh()->price_breakdown[MediaChargeAttestation::KEY]['amount'])->toBe($expected)
        ->and((string) $this->attempt->fresh()->price_amount_micros)->toBe((string) $micros)
        ->and($this->ledger->walletSnapshot($this->companyId)->reserved)->toBe('0.000000000000');
    durableBillingCallback($this->attempt, $this->ready + ['cost' => '90']);
    expect($this->ledger->settle($posted->id)->chargedAmount)->toBe('0.000000000000')
        ->and($posted->fresh()->settled_amount)->toBe($expected);
})->with([
    'concordant' => [40001, 'provider', '4.0001', '4.00005', '0.040001000000'],
    'only callback' => [null, null, null, '4', '0.040000000000'],
    'calculated estimate' => [10000, 'calculated', null, '4', '0.040000000000'],
    'zero' => [null, null, null, '0', '0.000000000000'],
]);

it('settles a pinned terminal single attempt independently of durable evidence insertion order', function (bool $callbackFirst, string $callbackCost, bool $concordant): void {
    $callback = $this->ready + ['cost' => $callbackCost, 'currency' => 'USD'];
    if ($callbackFirst) {
        durableBillingCallback($this->attempt, $callback);
    }
    $this->recorder->recordPolling($this->generation->id, $this->attempt->id, $this->attempt->provider, null, 'job-a', $this->ready + ['cost' => '4']);
    if (! $callbackFirst) {
        durableBillingCallback($this->attempt, $callback);
    }

    expect(ImageGenerationProviderEvent::query()->where('attempt_id', $this->attempt->id)->pluck('event_kind')->all())
        ->toEqualCanonicalizing(['polling', 'webhook']);
    $first = $this->ledger->settle($this->hold->id);
    $beforeRetry = $this->ledger->walletSnapshot($this->companyId);
    expect($first->unknown)->toBe(! $concordant)
        ->and($first->chargedAmount)->toBe($concordant ? '0.040000000000' : '0.000000000000');

    $retry = $this->ledger->settle($this->hold->id);
    $reservation = BillingReservation::findOrFail($this->hold->id);
    $wallet = $this->ledger->walletSnapshot($this->companyId);
    $breakdown = $this->generation->fresh()->price_breakdown;
    expect($retry->chargedAmount)->toBe('0.000000000000')
        ->and($retry->unknown)->toBe(! $concordant)
        ->and($wallet->balance)->toBe($beforeRetry->balance)
        ->and($wallet->reserved)->toBe($beforeRetry->reserved)
        ->and($breakdown[FallbackBillingPolicy::POLICY_KEY])->not->toHaveKey('absorption_frozen');

    if ($concordant) {
        expect($breakdown[MediaChargeAttestation::KEY]['amount'])->toBe('0.040000000000')
            ->and($breakdown[MediaChargeAttestation::KEY]['currency'])->toBe('USD')
            ->and($reservation->status)->toBe(BillingReservation::STATUS_SETTLED)
            ->and($reservation->settled_amount)->toBe('0.040000000000')
            ->and($reservation->source_currency)->toBe('USD')
            ->and($wallet->balance)->toBe('0.960000000000')
            ->and($wallet->reserved)->toBe('0.000000000000');
    } else {
        expect($breakdown)->not->toHaveKey(MediaChargeAttestation::KEY)
            ->and($reservation->status)->toBe(BillingReservation::STATUS_UNKNOWN)
            ->and($reservation->settled_amount)->toBeNull()
            ->and($wallet->balance)->toBe('1.000000000000')
            ->and($wallet->reserved)->toBe('0.200000000000');
    }
})->with([
    'concordant poll then callback' => [false, '4', true],
    'concordant callback then poll' => [true, '4', true],
    'divergent poll then callback' => [false, '4.0001', false],
    'divergent callback then poll' => [true, '4.0001', false],
]);

it('never settles or absorbs a conflicting or unverified component', function (array $payload, ?string $currency, bool $unreadable): void {
    $this->attempt->update([
        'status' => GenerationStatus::Failed,
        'price_amount_micros' => $currency === null ? null : 40000,
        'price_currency' => $currency,
        'price_source' => $currency === null ? null : 'provider',
        'price_breakdown' => [FallbackBillingPolicy::POLICY_KEY => FallbackBillingPolicy::attemptFailureMarker('provider_poll')],
    ]);
    $this->mediaAttempt($this->generation, 5000, 'USD', 2);
    $event = durableBillingCallback($this->attempt, ['status' => 'Failed'] + $payload);
    if ($unreadable) {
        $event->update(['payload' => null]);
    } else {
        $this->recorder->recordPolling($this->generation->id, $this->attempt->id, $this->attempt->provider, null, 'job-a', ['status' => 'Error', 'cost' => '4']);
    }
    $result = $this->ledger->settle($this->hold->id);
    $breakdown = $this->generation->fresh()->price_breakdown;
    expect($result->unknown)->toBeTrue()
        ->and($breakdown)->not->toHaveKey(MediaChargeAttestation::KEY)
        ->and($breakdown[FallbackBillingPolicy::POLICY_KEY])->not->toHaveKey('absorption_frozen')
        ->and($this->ledger->walletSnapshot($this->companyId)->balance)->toBe('1.000000000000')
        ->and($this->ledger->walletSnapshot($this->companyId)->reserved)->toBe('0.200000000000');
})->with([
    'different micros' => [['cost' => '4.0001'], null, false],
    'same micros different currency' => [['cost' => '4'], 'EUR', false],
    'malformed' => [['cost' => 'unavailable'], 'USD', false],
    'unreadable and only failure status' => [[], null, true],
]);

it('charges a verified failed component rather than absorbing it and preserves unrelated live corrections', function (): void {
    $this->attempt->update([
        'status' => GenerationStatus::Failed,
        'price_breakdown' => [FallbackBillingPolicy::POLICY_KEY => FallbackBillingPolicy::attemptFailureMarker('provider_poll')],
    ]);
    durableBillingCallback($this->attempt, ['status' => 'Error', 'cost' => '2']);
    $success = $this->mediaAttempt($this->generation, 5000, 'USD', 2);
    expect($this->ledger->settle($this->hold->id)->chargedAmount)->toBe('0.025000000000')
        ->and($this->attempt->fresh()->price_amount_micros)->toBeNull()
        ->and($this->generation->fresh()->price_breakdown[FallbackBillingPolicy::POLICY_KEY])->not->toHaveKey('absorption_frozen');
    durableBillingCallback($this->attempt, ['status' => 'Error', 'cost' => '9']);
    $success->update(['price_amount_micros' => 7000]);
    expect($this->ledger->settle($this->hold->id)->chargedAmount)->toBe('0.002000000000')
        ->and($this->ledger->settle($this->hold->id)->chargedAmount)->toBe('0.000000000000')
        ->and($this->ledger->walletSnapshot($this->companyId)->balance)->toBe('0.973000000000');
});

it('uses independent poll proof with an unreadable callback and debits the frozen price despite later events and changed mutable amounts', function (): void {
    durableBillingCallback($this->attempt, $this->ready)->update(['payload' => null]);
    $this->recorder->recordPolling($this->generation->id, $this->attempt->id, $this->attempt->provider, null, 'job-a', $this->ready + ['cost' => '3']);
    expect(app(FallbackBillingPolicy::class)->freezeIfEligible($this->generation))->toBeTrue();
    $this->attempt->update(['price_amount_micros' => 99999, 'price_currency' => 'EUR']);
    durableBillingCallback($this->attempt, $this->ready + ['cost' => '5']);
    $result = $this->ledger->settle($this->hold->id);
    expect($result->chargedAmount)->toBe('0.030000000000')
        ->and($result->sourceCurrency)->toBe('USD')
        ->and($this->ledger->walletSnapshot($this->companyId)->balance)->toBe('0.970000000000');

    $this->attempt->update(['price_amount_micros' => 120000, 'price_currency' => 'EUR']);
    $replay = $this->ledger->settle($this->hold->id);
    $posted = BillingReservation::findOrFail($this->hold->id);
    $wallet = $this->ledger->walletSnapshot($this->companyId);
    expect($replay->chargedAmount)->toBe('0.000000000000')
        ->and($replay->unknown)->toBeFalse()
        ->and($replay->sourceAmount)->toBe('0.030000000000')
        ->and($replay->sourceCurrency)->toBe('USD')
        ->and($posted->settled_amount)->toBe('0.030000000000')
        ->and($posted->source_currency)->toBe('USD')
        ->and($wallet->balance)->toBe('0.970000000000')
        ->and($wallet->reserved)->toBe('0.000000000000');
});

it('renders the posted customer charge alongside unknown supplier billing on authenticated fallback status', function (bool $concordant): void {
    $this->useMediaProjectKey($this->generation->project);
    $this->attempt->update(['attempt_number' => 2]);
    if ($concordant) {
        $this->attempt->update(['price_amount_micros' => 40000, 'price_currency' => 'USD', 'price_source' => 'provider']);
        $this->recorder->recordPolling($this->generation->id, $this->attempt->id, $this->attempt->provider, null, 'job-a', $this->ready + ['cost' => '4']);
    }
    $this->mediaAttempt($this->generation, null, null)->update([
        'status' => GenerationStatus::Failed,
        'price_breakdown' => [FallbackBillingPolicy::POLICY_KEY => FallbackBillingPolicy::attemptFailureMarker('provider_poll')],
    ]);
    durableBillingCallback($this->attempt, $this->ready + ['cost' => '4']);
    app(MediaBillingAggregateService::class)->reconcile($this->generation);

    $posted = BillingReservation::findOrFail($this->hold->id);
    expect($posted->settled_amount)->toBe('0.040000000000')
        ->and($posted->source_currency)->toBe('USD')
        ->and($this->ledger->walletSnapshot($this->companyId)->balance)->toBe('0.960000000000');

    if ($concordant) {
        $this->attempt->update(['price_amount_micros' => 90000, 'price_currency' => 'EUR']);
        $replay = $this->ledger->settle($posted->id);
        expect($replay->chargedAmount)->toBe('0.000000000000')
            ->and($replay->unknown)->toBeFalse()
            ->and($replay->sourceAmount)->toBe('0.040000000000')
            ->and($replay->sourceCurrency)->toBe('USD')
            ->and($posted->fresh()->settled_amount)->toBe($posted->settled_amount)
            ->and($posted->fresh()->source_currency)->toBe($posted->source_currency)
            ->and($this->ledger->walletSnapshot($this->companyId)->balance)->toBe('0.960000000000');
    }

    $response = $this->getJson("/api/v1/images/generations/{$this->generation->id}")
        ->assertOk()->assertJsonMissingPath('data.price')->assertJsonMissingPath('data.cost_usd');
    expect($response->json('data.billing'))->toBe([
        'observation_unit' => 'generation',
        'provenance' => 'unknown',
        'amount' => null,
        'currency' => 'XXX',
        'currency_kind' => 'non_currency_unknown_bucket',
        'cost_category' => 'image_generation',
        'customer_charge' => [
            'version' => 'verified-fallback-v1',
            'scope' => 'verified_components',
            'provenance' => 'priced',
            'amount' => $posted->settled_amount,
            'currency' => $posted->source_currency,
            'currency_kind' => 'currency',
            'observation_unit' => 'generation',
            'cost_category' => 'image_generation',
            'attempts_total' => 2,
            'submitted_attempts' => 2,
            'priced_attempts' => 1,
            'absorbed_unknown_failed_attempts' => 1,
            'unresolved_attempts' => 0,
            'absorption_frozen' => true,
            'source_cost_provenance' => 'unknown',
        ],
    ])->and($this->attempt->fresh()->price_amount_micros)->toBe($concordant ? '90000' : null)
        ->and($this->attempt->fresh()->price_currency)->toBe($concordant ? 'EUR' : null);
})->with([
    'recovered callback' => [false],
    'concordant persisted, poll and callback prices' => [true],
]);

it('lets the webhook job settle from its own processing event without waiting', function (): void {
    $this->attempt->update(['status' => GenerationStatus::Processing, 'completed_at' => null]);
    $this->generation->update(['status' => GenerationStatus::Processing]);
    $event = durableBillingCallback($this->attempt, ['status' => 'Error', 'cost' => '3']);
    (new ProcessProviderWebhookEvent($event->id))->handle(app(ProviderWebhookProcessor::class));
    expect($event->fresh()->status)->toBe(ProviderEventStatus::Accepted->value)
        ->and(BillingReservation::findOrFail($this->hold->id)->settled_amount)->toBe('0.030000000000')
        ->and($this->ledger->walletSnapshot($this->companyId)->balance)->toBe('0.970000000000');
});
