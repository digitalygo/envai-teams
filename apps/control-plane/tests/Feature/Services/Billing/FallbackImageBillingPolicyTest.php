<?php

declare(strict_types=1);

use App\Actions\v1\Image\Generate;
use App\Http\Resources\v1\Image\ImageGenerationStatusResource;
use App\Jobs\AI\PollImageGenerationRequest;
use App\Jobs\AI\SubmitSynchronousImageGeneration;
use App\Models\BillingMediaAggregate;
use App\Models\BillingReservation;
use App\Models\BillingTransaction;
use App\Models\BillingWallet;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationDeliveryEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Models\MediaBillingAggregate;
use App\Models\MediaStorageObject;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\GeneratedImageData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\NormalizedFailureData;
use App\Services\AI\Data\Responses\PriceData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Helpers\DtoRehydrationHelper;
use App\Services\AI\Helpers\ProviderEventRecorder;
use App\Services\AI\Lifecycle\FallbackOrchestrator;
use App\Services\AI\Lifecycle\ProviderWebhookProcessor;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use App\Services\AI\ProviderDispatcher;
use App\Services\AI\ProviderRegistry;
use App\Services\AI\Providers\BlackForestLabs\BlackForestLabsProviderDriver;
use App\Services\AI\Providers\BlackForestLabs\Images\Flux2Max;
use App\Services\AI\Providers\Fal\FalProviderDriver;
use App\Services\AI\Providers\Fal\Images\NanoBanana2 as FalNanoBanana2;
use App\Services\AI\Providers\Vertex\Images\NanoBanana2 as VertexNanoBanana2;
use App\Services\AI\Providers\Vertex\VertexProviderDriver;
use App\Services\Auth\ApiKeyService;
use App\Services\Billing\BillingException;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\Data\ReservationContext;
use App\Services\Billing\Data\ReservationSource;
use App\Services\Billing\FallbackBillingPolicy;
use App\Services\Billing\MediaChargeAttestation;
use App\Services\Media\GenerationPurgeService;
use App\Services\Media\MediaBillingAggregateService;
use App\Services\Media\StagedUploadService;
use App\Services\Tenancy\ProjectContext;
use Carbon\CarbonImmutable;
use Illuminate\Http\Client\Factory as HttpClientFactory;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;
use Tests\Support\BillingFixtures;

uses(BillingFixtures::class);

beforeEach(function (): void {
    Http::fake();
    Storage::fake('local');
    config()->set('billing.enabled', true);
    config()->set('envai.media.encryption_enabled', false);
});

function createPinnedMediaGeneration(
    $company,
    $project,
    $apiKey,
    $workspace,
    string $holdAmount = '0.200000000000',
    bool $pinned = true,
    ?array $customPolicyPin = null,
): array {
    $ledger = app(BillingLedger::class);
    $now = now('UTC');

    $request = new ImageGenerationRequestRecord;
    $request->id = 'igr_'.(string) Str::ulid();
    $request->project_id = (string) $project->getKey();
    $request->api_key_id = (string) $apiKey->getKey();
    $request->model = 'google/nano-banana-2';
    $request->provider = 'replicate';
    $request->status = GenerationStatus::Accepted;
    $request->webhook_url = 'https://example.com/webhook';
    $request->callback_token = (string) Str::uuid();
    $request->request_payload = [
        'model' => 'google/nano-banana-2',
        'prompt' => 'A private prompt',
        'webhook_url' => 'https://example.com/webhook',
    ];
    if ($pinned) {
        $request->price_breakdown = [
            FallbackBillingPolicy::POLICY_KEY => $customPolicyPin ?? FallbackBillingPolicy::initialPin(),
        ];
    }
    $request->created_at = $now;
    $request->expires_at = $now->copy()->addHours(2);
    $request->save();

    app(MediaBillingAggregateService::class)->captureUnknown($request);

    $reservation = $ledger->reserve(
        new ReservationContext(
            (string) $company->getKey(),
            (string) $project->getKey(),
            (string) $apiKey->getKey(),
            (string) $workspace->getKey(),
            null,
            null,
            'media_generation',
            (string) $request->getKey(),
        ),
        new ReservationSource('media_generation', (string) $request->getKey(), null, null, null),
        $holdAmount,
        'media_generation:'.$request->getKey(),
    );

    return [$request->fresh(), $reservation];
}

function createAttempt(
    ImageGenerationRequestRecord $request,
    int $attemptNumber,
    GenerationStatus $status,
    ?int $priceMicros = null,
    ?string $priceCurrency = null,
    bool $submitted = true,
    ?string $certaintyOrigin = null,
    string $provider = 'replicate',
    ?string $errorCode = null,
): ImageGenerationAttemptRecord {
    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $request->getKey();
    $attempt->attempt_number = $attemptNumber;
    $attempt->provider = $provider;
    $attempt->model = $provider === 'replicate' ? 'replicate/google/nano-banana-2' : $provider.'/nano-banana-2';
    $attempt->canonical_model = 'google/nano-banana-2';
    $attempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
    $attempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
    $attempt->callback_token = (string) Str::uuid();
    $attempt->request_payload = $request->request_payload;
    $attempt->effective_payload = $request->request_payload;
    $attempt->status = $status;
    $attempt->submitted_at = $submitted ? now('UTC') : null;
    $attempt->completed_at = $status->isTerminal() ? now('UTC') : null;
    $attempt->error_code = $errorCode;
    $attempt->price_amount_micros = $priceMicros;
    $attempt->price_currency = $priceCurrency;
    $attempt->price_source = $priceMicros !== null ? 'provider_reported' : null;
    if ($certaintyOrigin !== null) {
        $attempt->price_breakdown = [
            FallbackBillingPolicy::POLICY_KEY => FallbackBillingPolicy::attemptFailureMarker($certaintyOrigin),
        ];
    }
    $attempt->save();

    $request->update([
        'current_attempt_id' => (string) $attempt->getKey(),
        'provider' => $provider,
    ]);

    return $attempt->fresh();
}

it('settles verified fallback with one priced success and one confirmed unpriced failure while preserving unknown source aggregates', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));
    $ledger->setLimit((string) $project->getKey(), null, '0.500000000000', null, $admin);
    $ledger->setLimit((string) $project->getKey(), (string) $apiKey->getKey(), '0.400000000000', null, $admin);

    [$request, $reservation] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);

    $attempt1 = createAttempt($request, 1, GenerationStatus::Failed, null, null, true, 'provider_submit_4xx', 'openai', 'provider_429');
    $attempt1->update(['superseded_at' => now('UTC')]);
    $attempt2 = createAttempt($request, 2, GenerationStatus::Succeeded, 40000, 'USD', true, null, 'replicate');

    $request->update([
        'status' => GenerationStatus::Succeeded,
        'completed_at' => now('UTC'),
        'submitted_at' => now('UTC'),
        'price_amount_micros' => 40000,
        'price_currency' => 'USD',
        'price_source' => 'provider_reported',
    ]);

    app(MediaBillingAggregateService::class)->reconcile($request->fresh());

    $wallet = $ledger->walletSnapshot((string) $company->getKey());
    $projectLimit = $ledger->getLimit((string) $project->getKey(), null, $admin);
    $keyLimit = $ledger->getLimit((string) $project->getKey(), (string) $apiKey->getKey(), $admin);
    $billingAggregate = BillingMediaAggregate::query()->where('project_id', $project->getKey())->firstOrFail();
    $sourceAggregate = MediaBillingAggregate::query()->where('project_id', $project->getKey())->firstOrFail();
    $settledReservation = BillingReservation::query()->whereKey($reservation->id)->firstOrFail();

    expect($wallet->balance)->toBe('0.960000000000')
        ->and($wallet->reserved)->toBe('0.000000000000')
        ->and($projectLimit->period->spent)->toBe('0.040000000000')
        ->and($keyLimit->period->spent)->toBe('0.040000000000')
        ->and($settledReservation->status)->toBe(BillingReservation::STATUS_SETTLED)
        ->and($settledReservation->settled_amount)->toBe('0.040000000000')
        ->and($billingAggregate->priced_total)->toBe('0.040000000000')
        ->and($billingAggregate->priced_observations)->toBe(1)
        ->and($billingAggregate->unknown_observations)->toBe(0)
        ->and($sourceAggregate->unknown_observations)->toBe(1)
        ->and($sourceAggregate->priced_observations)->toBe(0);

    $response = $this->withHeaders([
        'Authorization' => 'Bearer '.$apiKey->plaintext_token_for_test,
    ])->getJson("/api/v1/images/generations/{$request->getKey()}");

    $resource = (new ImageGenerationStatusResource($request->fresh()))->response()->getData(true)['data'];

    expect($resource['billing'])->toMatchArray([
        'observation_unit' => 'generation',
        'provenance' => 'unknown',
        'amount' => null,
        'currency' => 'XXX',
        'currency_kind' => 'non_currency_unknown_bucket',
        'cost_category' => 'image_generation',
    ])->and($resource['billing']['customer_charge'])->toBe([
        'version' => 'verified-fallback-v1',
        'scope' => 'verified_components',
        'provenance' => 'priced',
        'amount' => '0.040000000000',
        'currency' => 'USD',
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
    ])->and(array_key_exists('cost_usd', $resource))->toBeFalse();

    $encodedCharge = json_encode($resource['billing']['customer_charge'], JSON_THROW_ON_ERROR);
    expect($encodedCharge)->not->toContain((string) $attempt1->getKey())
        ->and($encodedCharge)->not->toContain((string) $attempt2->getKey())
        ->and($encodedCharge)->not->toContain('A private prompt');
});

it('settles all-failed confirmed fallback at zero EUR customer charge without marking supplier cost as zero', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request, $reservation] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);

    $attempt1 = createAttempt($request, 1, GenerationStatus::Failed, null, null, true, 'provider_submit_4xx', 'openai', 'provider_429');
    $attempt1->update(['superseded_at' => now('UTC')]);
    createAttempt($request, 2, GenerationStatus::Failed, null, null, true, 'provider_webhook', 'replicate', 'replicate_error');

    $request->update([
        'status' => GenerationStatus::Failed,
        'completed_at' => now('UTC'),
        'submitted_at' => now('UTC'),
    ]);

    app(MediaBillingAggregateService::class)->reconcile($request->fresh());

    $wallet = $ledger->walletSnapshot((string) $company->getKey());
    $settledReservation = BillingReservation::query()->whereKey($reservation->id)->firstOrFail();
    $resource = (new ImageGenerationStatusResource($request->fresh()))->response()->getData(true)['data'];

    expect($wallet->balance)->toBe('1.000000000000')
        ->and($wallet->reserved)->toBe('0.000000000000')
        ->and($settledReservation->status)->toBe(BillingReservation::STATUS_SETTLED)
        ->and($settledReservation->settled_amount)->toBe('0.000000000000')
        ->and($resource['billing']['provenance'])->toBe('unknown')
        ->and($resource['billing']['amount'])->toBeNull()
        ->and($resource['billing']['currency'])->toBe('XXX')
        ->and($resource['billing']['customer_charge'])->toMatchArray([
            'version' => 'verified-fallback-v1',
            'amount' => '0.000000000000',
            'currency' => 'EUR',
            'priced_attempts' => 0,
            'absorbed_unknown_failed_attempts' => 2,
            'submitted_attempts' => 2,
            'attempts_total' => 2,
            'unresolved_attempts' => 0,
            'absorption_frozen' => true,
            'source_cost_provenance' => 'unknown',
        ]);
});

it('includes priced failed attempts and converts mixed USD and EUR to EUR at 1:1 parity', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);

    $attempt1 = createAttempt($request, 1, GenerationStatus::Failed, 10000, 'USD', true, null, 'replicate', 'replicate_error');
    $attempt1->update(['superseded_at' => now('UTC')]);
    $attempt2 = createAttempt($request, 2, GenerationStatus::Failed, null, null, true, 'provider_poll', 'fal', 'fal_error');
    $attempt2->update(['superseded_at' => now('UTC')]);
    createAttempt($request, 3, GenerationStatus::Succeeded, 25000, 'EUR', true, null, 'black_forest_labs');

    $request->update([
        'status' => GenerationStatus::Succeeded,
        'completed_at' => now('UTC'),
        'submitted_at' => now('UTC'),
    ]);

    app(MediaBillingAggregateService::class)->reconcile($request->fresh());

    $resource = (new ImageGenerationStatusResource($request->fresh()))->response()->getData(true)['data'];

    expect($ledger->walletSnapshot((string) $company->getKey())->balance)->toBe('0.965000000000')
        ->and($resource['billing']['customer_charge'])->toMatchArray([
            'amount' => '0.035000000000',
            'currency' => 'EUR',
            'attempts_total' => 3,
            'submitted_attempts' => 3,
            'priced_attempts' => 2,
            'absorbed_unknown_failed_attempts' => 1,
        ]);
});

it('fails closed and keeps hold open for non-absorbable outcomes', function (
    string $case,
    GenerationStatus $attempt1Status,
    ?string $attempt1Origin,
    ?int $attempt2Micros,
    ?string $attempt2Currency,
    GenerationStatus $attempt2Status,
    int $attemptCount,
): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request, $reservation] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace, '0.200000000000');

    $attempt1 = createAttempt($request, 1, $attempt1Status, null, null, true, $attempt1Origin, 'openai', $case);
    if ($attemptCount === 2) {
        $attempt1->update(['superseded_at' => now('UTC')]);
        createAttempt($request, 2, $attempt2Status, $attempt2Micros, $attempt2Currency, true, null, 'replicate');
    }

    $request->update([
        'status' => $attemptCount === 2 ? $attempt2Status : $attempt1Status,
        'completed_at' => now('UTC'),
        'submitted_at' => now('UTC'),
    ]);

    app(MediaBillingAggregateService::class)->reconcile($request->fresh());

    $lockedReservation = BillingReservation::query()->whereKey($reservation->id)->firstOrFail();
    $resource = (new ImageGenerationStatusResource($request->fresh()))->response()->getData(true)['data'];

    expect($lockedReservation->status)->toBe(BillingReservation::STATUS_UNKNOWN)
        ->and($ledger->walletSnapshot((string) $company->getKey())->reserved)->toBe('0.200000000000')
        ->and(array_key_exists('customer_charge', $resource['billing']))->toBeFalse();
})->with([
    'generic_failed_without_certainty' => ['generic_failed', GenerationStatus::Failed, null, 40000, 'USD', GenerationStatus::Succeeded, 2],
    'transport_error' => ['provider_transport_error', GenerationStatus::Failed, null, 40000, 'USD', GenerationStatus::Succeeded, 2],
    'http_408_timeout' => ['provider_timeout', GenerationStatus::Failed, null, 40000, 'USD', GenerationStatus::Succeeded, 2],
    'worker_timeout' => ['provider_worker_timeout', GenerationStatus::Failed, null, 40000, 'USD', GenerationStatus::Succeeded, 2],
    'http_5xx' => ['provider_5xx', GenerationStatus::Failed, null, 40000, 'USD', GenerationStatus::Succeeded, 2],
    'unusable_2xx' => ['openai_no_data', GenerationStatus::Failed, null, 40000, 'USD', GenerationStatus::Succeeded, 2],
    'cancelled_attempt' => ['cancelled', GenerationStatus::Cancelled, null, 40000, 'USD', GenerationStatus::Succeeded, 2],
    'unpriced_success' => ['unpriced_success', GenerationStatus::Succeeded, null, 40000, 'USD', GenerationStatus::Succeeded, 2],
    'unsupported_currency_jpy' => ['unsupported_jpy', GenerationStatus::Failed, 'provider_webhook', 40000, 'JPY', GenerationStatus::Succeeded, 2],
    'single_attempt_no_fallback' => ['single_attempt', GenerationStatus::Failed, 'provider_webhook', null, null, GenerationStatus::Failed, 1],
]);

it('leaves legacy unmarked and malformed policy versions unchanged and blocks client pin injection', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    [$legacy, $legacyRes] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace, '0.200000000000', false);
    $l1 = createAttempt($legacy, 1, GenerationStatus::Failed, null, null, true, 'provider_webhook', 'replicate');
    $l1->update(['superseded_at' => now('UTC')]);
    createAttempt($legacy, 2, GenerationStatus::Succeeded, 40000, 'USD', true, null, 'replicate');
    $legacy->update(['status' => GenerationStatus::Succeeded, 'completed_at' => now('UTC')]);
    app(MediaBillingAggregateService::class)->reconcile($legacy->fresh());

    $legacyResource = (new ImageGenerationStatusResource($legacy->fresh()))->response()->getData(true)['data'];
    expect(BillingReservation::query()->whereKey($legacyRes->id)->firstOrFail()->status)->toBe(BillingReservation::STATUS_UNKNOWN)
        ->and(array_key_exists('customer_charge', $legacyResource['billing']))->toBeFalse();

    [$malformed, $malformedRes] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace, '0.200000000000', true, ['version' => 'unknown-v99']);
    $m1 = createAttempt($malformed, 1, GenerationStatus::Failed, null, null, true, 'provider_webhook', 'replicate');
    $m1->update(['superseded_at' => now('UTC')]);
    createAttempt($malformed, 2, GenerationStatus::Succeeded, 40000, 'USD', true, null, 'replicate');
    $malformed->update(['status' => GenerationStatus::Succeeded, 'completed_at' => now('UTC')]);
    app(MediaBillingAggregateService::class)->reconcile($malformed->fresh());

    $malformedResource = (new ImageGenerationStatusResource($malformed->fresh()))->response()->getData(true)['data'];
    expect(BillingReservation::query()->whereKey($malformedRes->id)->firstOrFail()->status)->toBe(BillingReservation::STATUS_UNKNOWN)
        ->and(array_key_exists('customer_charge', $malformedResource['billing']))->toBeFalse();

    [, $token] = app(ApiKeyService::class)->createForProject($project, $admin, 'test-key');
    $response = $this->withHeaders([
        'Authorization' => 'Bearer '.$token,
    ])->postJson('/api/v1/images/generations', [
        'model' => 'google/nano-banana-2',
        'prompt' => 'Test',
        'webhook_url' => 'https://example.com/webhook',
        '_envai_billing_policy' => ['version' => 'verified-fallback-v1'],
    ]);

    $response->assertStatus(422);
});

it('freezes absorbed attempts before settlement, ignores late prices on absorbed attempts, adjusts non-absorbed revisions idempotently, and blocks per-attempt settlement bypass', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request, $reservation] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);

    $attempt1 = createAttempt($request, 1, GenerationStatus::Failed, null, null, true, 'provider_submit_4xx', 'openai', 'provider_429');
    $attempt1->update(['superseded_at' => now('UTC')]);
    $attempt2 = createAttempt($request, 2, GenerationStatus::Succeeded, 40000, 'USD', true, null, 'replicate');

    $request->update([
        'status' => GenerationStatus::Succeeded,
        'completed_at' => now('UTC'),
        'submitted_at' => now('UTC'),
    ]);

    app(MediaBillingAggregateService::class)->reconcile($request->fresh());
    expect($ledger->walletSnapshot((string) $company->getKey())->balance)->toBe('0.960000000000');

    expect(fn () => $ledger->settle($reservation->id, null, null, (string) $attempt1->getKey()))
        ->toThrow(BillingException::class);

    $attempt1->update([
        'price_amount_micros' => 25000,
        'price_currency' => 'USD',
        'price_source' => 'provider_reported',
    ]);
    app(MediaBillingAggregateService::class)->reconcile($request->fresh());

    $afterLatePrice = (new ImageGenerationStatusResource($request->fresh()))->response()->getData(true)['data'];
    expect($ledger->walletSnapshot((string) $company->getKey())->balance)->toBe('0.960000000000')
        ->and($afterLatePrice['billing']['provenance'])->toBe('priced')
        ->and($afterLatePrice['billing']['customer_charge']['amount'])->toBe('0.040000000000')
        ->and($afterLatePrice['billing']['customer_charge']['priced_attempts'])->toBe(1)
        ->and($afterLatePrice['billing']['customer_charge']['absorbed_unknown_failed_attempts'])->toBe(1)
        ->and($afterLatePrice['billing']['customer_charge']['source_cost_provenance'])->toBe('priced');

    $attempt2->update(['price_amount_micros' => 50000]);
    app(MediaBillingAggregateService::class)->reconcile($request->fresh());
    app(MediaBillingAggregateService::class)->reconcile($request->fresh());

    expect($ledger->walletSnapshot((string) $company->getKey())->balance)->toBe('0.950000000000');

    DB::enableQueryLog();
    DB::flushQueryLog();
    $pureResource = (new ImageGenerationStatusResource($request->fresh()))->response()->getData(true)['data'];
    $queries = DB::getQueryLog();
    DB::disableQueryLog();

    $writeQueries = array_filter($queries, fn (array $q): bool => preg_match('/^\s*(insert|update|delete)\b/i', $q['query']) === 1);
    expect($writeQueries)->toBe([])
        ->and($pureResource['billing']['customer_charge']['amount'])->toBe('0.050000000000');
    Http::assertNothingSent();
});

it('pins new Generate acceptances and preserves the private policy pin across ResultFinalizer without leaking into usage', function (): void {
    Queue::fake();
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey] = $this->billingProject($company, $admin);
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '1.00'));

    $context = ProjectContext::forJob((string) $project->getKey(), (string) $apiKey->getKey(), (string) $admin->getKey());
    $payload = [
        'model' => 'google/nano-banana-2',
        'prompt' => 'A scenic landscape',
        'webhook_url' => 'https://example.com/webhook',
    ];

    $record = app(Generate::class)->handle(
        new ImageGenerationRequestData(
            model: 'google/nano-banana-2',
            prompt: 'A scenic landscape',
            webhookUrl: 'https://example.com/webhook',
        ),
        $payload,
        $context,
    );

    expect($record->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['version'] ?? null)->toBe('verified-fallback-v1');

    $attempt1 = $record->attempts()->firstOrFail();
    $attempt1->update(['submitted_at' => now('UTC'), 'status' => GenerationStatus::Submitted]);
    $attempt1 = $attempt1->fresh();
    $finalizer = app(ResultFinalizer::class);
    $attempt1 = $finalizer->finalizeAttempt($attempt1, new LifecycleUpdateData(
        status: GenerationStatus::Failed,
        failure: new NormalizedFailureData('provider_429', 'Rate limit'),
        providerConfirmedFailure: true,
        failureCertaintyOrigin: 'provider_submit_4xx',
    ));

    $attempt2 = createAttempt($record, 2, GenerationStatus::Accepted, null, null, true, null, 'fal');
    $attempt1->update(['superseded_at' => now('UTC')]);
    $attempt2 = $finalizer->finalizeAttempt($attempt2, new LifecycleUpdateData(
        status: GenerationStatus::Succeeded,
        response: new ImageGenerationResponseData(
            provider: 'fal',
            model: 'fal-ai/nano-banana-2',
            prompt: 'A scenic landscape',
            images: [new GeneratedImageData(null, 'image/png', base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII='), null, format: 'png')],
        ),
        price: new PriceData(30000, 'USD', 'provider_reported', ['base' => 0.03]),
    ));

    $finalRecord = $finalizer->finalizeRequestFromAttempt($record->fresh(), $attempt2->fresh());

    expect($finalRecord->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['version'] ?? null)->toBe('verified-fallback-v1')
        ->and($finalRecord->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['absorption_frozen'] ?? null)->toBeTrue()
        ->and($finalRecord->usage)->not->toHaveKey(FallbackBillingPolicy::POLICY_KEY)
        ->and($finalRecord->usage)->not->toHaveKey('absorbed_attempt_ids');
});

it('matches the canonical cross-repo customer_charge wire contract fixture with synthetic IDs only', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $attempt1 = createAttempt($request, 1, GenerationStatus::Failed, null, null, true, 'provider_webhook', 'replicate', 'replicate_error');
    $attempt1->update(['superseded_at' => now('UTC')]);
    createAttempt($request, 2, GenerationStatus::Succeeded, 40000, 'USD', true, null, 'fal');
    $request->update(['status' => GenerationStatus::Succeeded, 'completed_at' => now('UTC')]);

    app(MediaBillingAggregateService::class)->reconcile($request->fresh());

    $wire = (new ImageGenerationStatusResource($request->fresh()))->response()->getData(true)['data']['billing'];

    expect($wire)->toBe([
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
            'amount' => '0.040000000000',
            'currency' => 'USD',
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
    ]);
});

it('tags certainty only on trusted explicit 4xx, webhook, and poll failures while preserving failure PriceData and tenancy guards', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    [, $token] = app(ApiKeyService::class)->createForProject($project, $admin, 'status-key');
    [$otherProject, $otherApiKey] = $this->billingProject($company, $admin);
    [, $otherToken] = app(ApiKeyService::class)->createForProject($otherProject, $admin, 'other-key');
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);

    $attemptWebhook = createAttempt($request, 1, GenerationStatus::Submitted, null, null, true, null, 'replicate');
    app(ProviderWebhookProcessor::class)->process($attemptWebhook, [
        'id' => 'pred_1',
        'status' => 'failed',
        'error' => 'Model execution failed',
    ]);
    $attemptWebhook->refresh();
    expect($attemptWebhook->status)->toBe(GenerationStatus::Failed)
        ->and(FallbackBillingPolicy::isAttemptConfirmedFailure($attemptWebhook))->toBeTrue()
        ->and($attemptWebhook->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['certainty_origin'] ?? null)->toBe('provider_webhook');

    $attemptCanceled = createAttempt($request, 2, GenerationStatus::Submitted, null, null, true, null, 'replicate');
    app(ProviderWebhookProcessor::class)->process($attemptCanceled, [
        'id' => 'pred_2',
        'status' => 'canceled',
    ]);
    $attemptCanceled->refresh();
    expect($attemptCanceled->status)->toBe(GenerationStatus::Cancelled)
        ->and(FallbackBillingPolicy::isAttemptConfirmedFailure($attemptCanceled))->toBeFalse();

    $attemptPricedFail = createAttempt($request, 3, GenerationStatus::Submitted, null, null, true, null, 'replicate');
    $attemptPricedFail = app(ResultFinalizer::class)->finalizeAttempt($attemptPricedFail, new LifecycleUpdateData(
        status: GenerationStatus::Failed,
        failure: new NormalizedFailureData('replicate_error', 'Failed with cost'),
        price: new PriceData(15000, 'USD', 'provider_reported', ['step' => 1]),
        providerConfirmedFailure: true,
        failureCertaintyOrigin: 'provider_poll',
    ));
    expect((string) $attemptPricedFail->price_amount_micros)->toBe('15000')
        ->and($attemptPricedFail->price_currency)->toBe('USD');

    $this->withHeaders(['Authorization' => 'Bearer '.$otherToken])
        ->getJson("/api/v1/images/generations/{$request->getKey()}")
        ->assertStatus(404);

    $this->travel(3)->hours();
    $this->withHeaders(['Authorization' => 'Bearer '.$token])
        ->getJson("/api/v1/images/generations/{$request->getKey()}")
        ->assertStatus(404);
});

function databaseClockNow(): CarbonImmutable
{
    $row = DB::selectOne("select date_trunc('second', clock_timestamp()) as t0");

    return CarbonImmutable::parse($row->t0);
}

function createPinnedMediaGenerationWithCreatedAt(
    $company,
    $project,
    $apiKey,
    $workspace,
    CarbonImmutable $createdAt,
): ImageGenerationRequestRecord {
    $request = new ImageGenerationRequestRecord;
    $request->id = 'igr_'.(string) Str::ulid();
    $request->project_id = (string) $project->getKey();
    $request->api_key_id = (string) $apiKey->getKey();
    $request->model = 'google/nano-banana-2';
    $request->provider = 'replicate';
    $request->status = GenerationStatus::Accepted;
    $request->webhook_url = 'https://example.com/webhook';
    $request->callback_token = (string) Str::uuid();
    $request->request_payload = [
        'model' => 'google/nano-banana-2',
        'prompt' => 'A private prompt',
        'webhook_url' => 'https://example.com/webhook',
    ];
    $request->price_breakdown = [
        FallbackBillingPolicy::POLICY_KEY => FallbackBillingPolicy::initialPin(),
    ];
    $request->created_at = $createdAt;
    $request->expires_at = $createdAt->addHours(2);
    $request->save();

    app(MediaBillingAggregateService::class)->captureUnknown($request);

    return $request->fresh();
}

function eligiblePinnedRequestWithCreatedAt($company, $project, $apiKey, $workspace, CarbonImmutable $createdAt): array
{
    $request = createPinnedMediaGenerationWithCreatedAt($company, $project, $apiKey, $workspace, $createdAt);
    $attempt1 = createAttempt($request, 1, GenerationStatus::Failed, null, null, true, 'provider_webhook', 'replicate', 'replicate_error');
    $attempt1->update(['superseded_at' => now('UTC')]);
    $attempt2 = createAttempt($request, 2, GenerationStatus::Succeeded, 40000, 'USD', true, null, 'replicate');
    $request->update(['status' => GenerationStatus::Succeeded, 'completed_at' => now('UTC'), 'submitted_at' => now('UTC')]);

    return [$request->fresh(), $attempt1->fresh(), $attempt2->fresh()];
}

function markPolicyFrozen(ImageGenerationRequestRecord $request, array $absorbedIds): ImageGenerationRequestRecord
{
    $request->update([
        'price_breakdown' => [
            FallbackBillingPolicy::POLICY_KEY => [
                'version' => FallbackBillingPolicy::VERSION,
                'absorption_frozen' => true,
                'absorbed_attempt_ids' => $absorbedIds,
            ],
        ],
    ]);

    return $request->fresh();
}

function eligiblePinnedRequest($company, $project, $apiKey, $workspace): array
{
    [$request, $reservation] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $attempt1 = createAttempt($request, 1, GenerationStatus::Failed, null, null, true, 'provider_webhook', 'replicate', 'replicate_error');
    $attempt1->update(['superseded_at' => now('UTC')]);
    $attempt2 = createAttempt($request, 2, GenerationStatus::Succeeded, 40000, 'USD', true, null, 'replicate');
    $request->update(['status' => GenerationStatus::Succeeded, 'completed_at' => now('UTC'), 'submitted_at' => now('UTC')]);

    return [$request->fresh(), $attempt1->fresh(), $attempt2->fresh(), $reservation];
}

function fallbackPolicyFrozenPin(ImageGenerationRequestRecord $request): array
{
    return $request->fresh()->price_breakdown[FallbackBillingPolicy::POLICY_KEY] ?? [];
}

it('purges expired fallback billing exactly once', function (bool $frozen, bool $settled, bool $legacy): void {
    $company = $this->billingCompany();
    [$project, $apiKey, $workspace] = $this->billingProject($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $this->travelTo(databaseClockNow()->subHours(2)->addSeconds($frozen ? 2 : -1));
    [$request, $failed, $priced, $reservation] = eligiblePinnedRequest($company, $project, $apiKey, $workspace);
    $deadline = $request->expires_at;
    if ($legacy) {
        $request->update(['price_breakdown' => [
            FallbackBillingPolicy::POLICY_KEY => [
                'version' => FallbackBillingPolicy::VERSION,
                'absorption_frozen' => true,
                'absorbed_attempt_ids' => [(string) $failed->getKey()],
                'frozen_at' => now('UTC')->toIso8601String(),
            ],
        ]]);
        $pin = fallbackPolicyFrozenPin($request);
        expect(CarbonImmutable::parse($pin['frozen_at'])->lt($deadline))->toBeTrue();
    } elseif ($frozen) {
        app(FallbackBillingPolicy::class)->freezeIfEligible($request);
        $snapshot = $request->fresh()->price_breakdown[MediaChargeAttestation::KEY];
        expect($snapshot['amount'])->toBe('0.040000000000')
            ->and($snapshot['currency'])->toBe('USD')
            ->and($snapshot['frozen_at'])->toBeLessThan($deadline->getTimestamp());
    } else {
        expect(fallbackPolicyFrozenPin($request))->toBe(FallbackBillingPolicy::initialPin());
    }
    if ($settled) {
        $ledger->settle($reservation->id);
    }
    $this->travelBack();
    $priced->update(['price_amount_micros' => 93000, 'price_currency' => 'EUR']);
    DB::selectOne('SELECT pg_sleep(GREATEST(0, EXTRACT(EPOCH FROM (expires_at - clock_timestamp())))) FROM image_generation_requests WHERE id = ?', [$request->getKey()]);

    $wallet = $ledger->walletSnapshot((string) $company->getKey());
    expect($request->fresh()->expires_at->equalTo($deadline))->toBeTrue()
        ->and($deadline->lte(databaseClockNow()))->toBeTrue()
        ->and(BillingReservation::query()->findOrFail($reservation->id)->status)
        ->toBe($settled ? BillingReservation::STATUS_SETTLED : BillingReservation::STATUS_HELD)
        ->and($wallet->balance)->toBe($settled ? '0.960000000000' : '1.000000000000')
        ->and($wallet->reserved)->toBe($settled ? '0.000000000000' : '0.200000000000')
        ->and(BillingMediaAggregate::query()->where('project_id', $project->getKey())->count())->toBe($settled ? 1 : 0);

    $purge = app(GenerationPurgeService::class);
    foreach ([1, 0] as $expectedPurged) {
        expect($purge->purgeExpiredRequests())->toBe($expectedPurged)
            ->and(ImageGenerationRequestRecord::query()->whereKey($request->getKey())->exists())->toBeFalse()
            ->and(ImageGenerationAttemptRecord::query()->where('request_id', $request->getKey())->exists())->toBeFalse()
            ->and(BillingReservation::query()->whereKey($reservation->id)->exists())->toBeFalse()
            ->and(BillingTransaction::query()->whereIn('kind', ['consumption', 'consumption_adjustment'])->exists())->toBeFalse();

        $wallet = $ledger->walletSnapshot((string) $company->getKey());
        $aggregate = BillingMediaAggregate::query()->where('project_id', $project->getKey())->sole();
        $supplier = MediaBillingAggregate::query()->where('project_id', $project->getKey())->sole();
        expect($wallet->balance)->toBe($frozen ? '0.960000000000' : '1.000000000000')
            ->and($wallet->reserved)->toBe($frozen ? '0.000000000000' : '0.200000000000')
            ->and($aggregate->api_key_id)->toBe($apiKey->getKey())
            ->and($aggregate->admission_day->toDateString())->toBe($request->created_at->copy()->utc()->toDateString())
            ->and($aggregate->currency)->toBe('EUR')
            ->and($aggregate->cost_category)->toBe('image_generation')
            ->and($aggregate->priced_total)->toBe($frozen ? '0.040000000000' : '0.000000000000')
            ->and($aggregate->priced_observations)->toBe($frozen ? 1 : 0)
            ->and($aggregate->unknown_observations)->toBe($frozen ? 0 : 1)
            ->and($aggregate->held_total)->toBe($wallet->reserved)
            ->and($aggregate->held_observations)->toBe($frozen ? 0 : 1)
            ->and($supplier->unknown_observations)->toBe(1)
            ->and($supplier->priced_observations)->toBe(0);
    }
    Http::assertNothingSent();
})->with([
    'first charge from absorption frozen before expiry' => [true, false, false],
    'no second charge for an already settled fallback' => [true, true, false],
    'unknown hold without a pre-expiry freeze' => [false, false, false],
    'unknown hold with a legacy ID-only pin' => [false, false, true],
]);

it('freezes only strictly before the original retention deadline and never extends the deadline', function (string $offset, bool $shouldFreeze): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '1.00'));

    $createdAt = match ($offset) {
        'before' => databaseClockNow()->subHours(2)->subMinutes(5),
        'at' => databaseClockNow()->subHours(2),
        default => databaseClockNow()->subHour(),
    };

    [$request] = eligiblePinnedRequestWithCreatedAt($company, $project, $apiKey, $workspace, $createdAt);
    $originalDeadline = $request->fresh()->expires_at->toIso8601String();

    app(FallbackBillingPolicy::class)->freezeIfEligible($request->fresh());

    $pin = fallbackPolicyFrozenPin($request);
    expect($request->fresh()->expires_at->toIso8601String())->toBe($originalDeadline);

    if ($shouldFreeze) {
        expect($pin['absorption_frozen'] ?? null)->toBeTrue()
            ->and($pin['absorbed_attempt_ids'] ?? null)->toHaveCount(1);
    } else {
        expect($pin['absorption_frozen'] ?? null)->not->toBeTrue();
    }
})->with([
    'before' => ['before', false],
    'at' => ['at', false],
    'after' => ['after', true],
]);

it('does not freeze when the stored deadline is already reached although the in-memory copy still looks active', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request] = eligiblePinnedRequestWithCreatedAt($company, $project, $apiKey, $workspace, databaseClockNow()->subHours(3));
    $stale = $request->fresh();
    $stale->expires_at = databaseClockNow()->addHour();

    app(FallbackBillingPolicy::class)->freezeIfEligible($stale);

    expect(fallbackPolicyFrozenPin($request)['absorption_frozen'] ?? null)->not->toBeTrue();
});

it('does not freeze while the generation key is lost but keeps already frozen evidence resolvable', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request] = eligiblePinnedRequest($company, $project, $apiKey, $workspace);
    $stagedUploads = app(StagedUploadService::class);

    config()->set('envai.media.encryption_enabled', true);
    app(FallbackBillingPolicy::class)->freezeIfEligible($request->fresh());
    expect(fallbackPolicyFrozenPin($request)['absorption_frozen'] ?? null)->not->toBeTrue();

    $stagedUploads->putGenerationKey((string) $request->getKey(), str_repeat('k', 32), now('UTC')->addHour());
    app(FallbackBillingPolicy::class)->freezeIfEligible($request->fresh());
    expect(fallbackPolicyFrozenPin($request)['absorption_frozen'] ?? null)->toBeTrue();

    $stagedUploads->deleteGenerationKey((string) $request->getKey());
    $charge = app(FallbackBillingPolicy::class)->resolveCustomerCharge($request->fresh());
    expect($charge)->not->toBeNull()
        ->and($charge['amount'])->toBe('0.040000000000');
});

it('keeps an already frozen mask when a stale unfrozen copy is frozen again', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request, $attempt1] = eligiblePinnedRequest($company, $project, $apiKey, $workspace);
    app(FallbackBillingPolicy::class)->freezeIfEligible($request->fresh());
    $frozenPin = fallbackPolicyFrozenPin($request);
    expect($frozenPin['absorption_frozen'] ?? null)->toBeTrue();

    $stale = $request->fresh();
    $stale->price_breakdown = [FallbackBillingPolicy::POLICY_KEY => FallbackBillingPolicy::initialPin()];
    app(FallbackBillingPolicy::class)->freezeIfEligible($stale);

    expect($stale->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['absorption_frozen'] ?? null)->toBeTrue()
        ->and(fallbackPolicyFrozenPin($request))->toBe($frozenPin)
        ->and($attempt1->getKey())->not->toBeEmpty();
});

it('does not freeze missing, non-terminal, unfinished, unsubmitted, or fully priced generations', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '1.00'));
    $policy = app(FallbackBillingPolicy::class);

    $missing = new ImageGenerationRequestRecord;
    $missing->id = 'igr_'.(string) Str::ulid();
    $missing->price_breakdown = [FallbackBillingPolicy::POLICY_KEY => FallbackBillingPolicy::initialPin()];
    $missing->expires_at = now('UTC')->addHour();
    $policy->freezeIfEligible($missing);
    expect($missing->exists)->toBeFalse();

    [$nonTerminal] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $nt1 = createAttempt($nonTerminal, 1, GenerationStatus::Failed, null, null, true, 'provider_webhook', 'replicate');
    $nt1->update(['superseded_at' => now('UTC')]);
    createAttempt($nonTerminal, 2, GenerationStatus::Succeeded, 40000, 'USD', true, null, 'replicate');
    $policy->freezeIfEligible($nonTerminal->fresh());
    expect(fallbackPolicyFrozenPin($nonTerminal)['absorption_frozen'] ?? null)->not->toBeTrue();

    [$unfinished] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $uf1 = createAttempt($unfinished, 1, GenerationStatus::Failed, null, null, true, 'provider_webhook', 'replicate');
    $uf1->update(['superseded_at' => now('UTC')]);
    createAttempt($unfinished, 2, GenerationStatus::Processing, null, null, true, null, 'replicate');
    $unfinished->update(['status' => GenerationStatus::Succeeded, 'completed_at' => now('UTC')]);
    $policy->freezeIfEligible($unfinished->fresh());
    expect(fallbackPolicyFrozenPin($unfinished)['absorption_frozen'] ?? null)->not->toBeTrue();

    [$unsubmitted] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $us1 = createAttempt($unsubmitted, 1, GenerationStatus::Failed, null, null, false, 'provider_webhook', 'replicate');
    $us1->update(['superseded_at' => now('UTC')]);
    createAttempt($unsubmitted, 2, GenerationStatus::Failed, null, null, false, 'provider_webhook', 'replicate');
    $unsubmitted->update(['status' => GenerationStatus::Failed, 'completed_at' => now('UTC')]);
    $policy->freezeIfEligible($unsubmitted->fresh());
    expect(fallbackPolicyFrozenPin($unsubmitted)['absorption_frozen'] ?? null)->not->toBeTrue();

    [$priced] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $p1 = createAttempt($priced, 1, GenerationStatus::Succeeded, 10000, 'USD', true, null, 'replicate');
    $p1->update(['superseded_at' => now('UTC')]);
    createAttempt($priced, 2, GenerationStatus::Succeeded, 20000, 'USD', true, null, 'replicate');
    $priced->update(['status' => GenerationStatus::Succeeded, 'completed_at' => now('UTC')]);
    $policy->freezeIfEligible($priced->fresh());
    expect(fallbackPolicyFrozenPin($priced)['absorption_frozen'] ?? null)->not->toBeTrue();
});

it('does not absorb unpriced failures with unsupported currencies or disabled failure markers', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '1.00'));
    $policy = app(FallbackBillingPolicy::class);

    [$request] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $attempt1 = createAttempt($request, 1, GenerationStatus::Failed, null, 'JPY', true, 'provider_webhook', 'replicate');
    $attempt1->update(['superseded_at' => now('UTC')]);
    createAttempt($request, 2, GenerationStatus::Succeeded, 40000, 'USD', true, null, 'replicate');
    $request->update(['status' => GenerationStatus::Succeeded, 'completed_at' => now('UTC')]);
    $policy->freezeIfEligible($request->fresh());
    expect(fallbackPolicyFrozenPin($request)['absorption_frozen'] ?? null)->not->toBeTrue()
        ->and(FallbackBillingPolicy::isAttemptConfirmedFailure($attempt1->fresh()))->toBeFalse();

    [$request2] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $attempt2 = createAttempt($request2, 1, GenerationStatus::Failed, null, null, true, 'provider_webhook', 'replicate');
    $attempt2->update(['price_breakdown' => [FallbackBillingPolicy::POLICY_KEY => ['provider_confirmed_failure' => false, 'certainty_origin' => 'provider_webhook']]]);
    $attempt2->update(['superseded_at' => now('UTC')]);
    createAttempt($request2, 2, GenerationStatus::Succeeded, 40000, 'USD', true, null, 'replicate');
    $request2->update(['status' => GenerationStatus::Succeeded, 'completed_at' => now('UTC')]);
    $policy->freezeIfEligible($request2->fresh());
    expect(fallbackPolicyFrozenPin($request2)['absorption_frozen'] ?? null)->not->toBeTrue();
});

it('counts submissions from provider identifiers and price alone when submitted timestamps are missing', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $attempt1 = createAttempt($request, 1, GenerationStatus::Failed, null, null, true, 'provider_webhook', 'replicate');
    $attempt1->update(['submitted_at' => null, 'provider_request_id' => 'req_identifier_only', 'superseded_at' => now('UTC')]);
    $attempt2 = createAttempt($request, 2, GenerationStatus::Failed, null, null, true, 'provider_webhook', 'replicate');
    $attempt2->update(['submitted_at' => null, 'provider_job_id' => 'job_identifier_only', 'superseded_at' => now('UTC')]);
    createAttempt($request, 3, GenerationStatus::Succeeded, 40000, 'USD', true, null, 'replicate');
    $attempt3 = $request->attempts()->where('attempt_number', 3)->firstOrFail();
    $attempt3->update(['submitted_at' => null]);
    $request->update(['status' => GenerationStatus::Succeeded, 'completed_at' => now('UTC')]);

    app(FallbackBillingPolicy::class)->freezeIfEligible($request->fresh());

    $pin = fallbackPolicyFrozenPin($request);
    expect($pin['absorption_frozen'] ?? null)->toBeTrue()
        ->and($pin['absorbed_attempt_ids'] ?? null)->toHaveCount(2);

    $charge = app(FallbackBillingPolicy::class)->resolveCustomerCharge($request->fresh());
    expect($charge)->not->toBeNull()
        ->and($charge['amount'])->toBe('0.040000000000')
        ->and($charge['submitted_attempts'])->toBe(3)
        ->and($charge['absorbed_unknown_failed_attempts'])->toBe(2);
});

it('does not absorb a status-only priced attempt that is not a confirmed failure', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $attempt1 = createAttempt($request, 1, GenerationStatus::Succeeded, 10000, 'USD', true, null, 'replicate');
    $attempt1->update(['superseded_at' => now('UTC')]);
    $attempt2 = createAttempt($request, 2, GenerationStatus::Succeeded, null, null, false, null, 'replicate');
    $attempt2->update(['submitted_at' => null]);
    $request->update(['status' => GenerationStatus::Succeeded, 'completed_at' => now('UTC')]);

    app(FallbackBillingPolicy::class)->freezeIfEligible($request->fresh());
    expect(fallbackPolicyFrozenPin($request)['absorption_frozen'] ?? null)->not->toBeTrue();

    $frozen = markPolicyFrozen($request->fresh(), [(string) $attempt1->getKey()]);
    expect(app(FallbackBillingPolicy::class)->resolveCustomerCharge($frozen))->toBeNull();
});

it('rejects frozen charge resolution when the frozen mask is empty, malformed, unknown, or mismatched', function (string $case): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '1.00'));
    $policy = app(FallbackBillingPolicy::class);

    [$request] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $attempt1 = createAttempt($request, 1, GenerationStatus::Failed, null, null, true, 'provider_webhook', 'replicate');
    $attempt1->update(['superseded_at' => now('UTC')]);
    $absorbedId = (string) $attempt1->getKey();

    match ($case) {
        'empty' => createAttempt($request, 2, GenerationStatus::Succeeded, 40000, 'USD', true, null, 'replicate'),
        'empty_string' => createAttempt($request, 2, GenerationStatus::Succeeded, 40000, 'USD', true, null, 'replicate'),
        'unknown' => createAttempt($request, 2, GenerationStatus::Succeeded, 40000, 'USD', true, null, 'replicate'),
        'missing_price' => createAttempt($request, 2, GenerationStatus::Succeeded, null, null, true, null, 'replicate'),
        'missing_currency' => createAttempt($request, 2, GenerationStatus::Succeeded, 40000, null, true, null, 'replicate'),
        'negative_price' => createAttempt($request, 2, GenerationStatus::Succeeded, -1, 'USD', true, null, 'replicate'),
        default => createAttempt($request, 2, GenerationStatus::Succeeded, 40000, 'JPY', true, null, 'replicate'),
    };

    $request->update(['status' => GenerationStatus::Succeeded, 'completed_at' => now('UTC')]);
    $absorbed = match ($case) {
        'empty' => [],
        'empty_string' => [''],
        'unknown' => ['igr_unknown_absorbed_mask'],
        default => [$absorbedId],
    };
    $frozen = markPolicyFrozen($request->fresh(), $absorbed);

    expect($policy->resolveCustomerCharge($frozen))->toBeNull();
})->with([
    'empty' => ['empty'],
    'empty_string' => ['empty_string'],
    'unknown' => ['unknown'],
    'missing_price' => ['missing_price'],
    'missing_currency' => ['missing_currency'],
    'negative_price' => ['negative_price'],
    'unsupported_currency' => ['unsupported_currency'],
]);

it('rejects frozen charge resolution for non-terminal, undersized, unfinished, or unsubmitted attempt sets', function (string $case): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '1.00'));
    $policy = app(FallbackBillingPolicy::class);

    [$request] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);

    match ($case) {
        'non_terminal' => createAttempt($request, 1, GenerationStatus::Failed, null, null, true, 'provider_webhook', 'replicate'),
        'single' => createAttempt($request, 1, GenerationStatus::Failed, null, null, true, 'provider_webhook', 'replicate'),
        'unfinished' => createAttempt($request, 1, GenerationStatus::Processing, null, null, true, null, 'replicate'),
        'unfinished_pair' => createAttempt($request, 1, GenerationStatus::Failed, null, null, true, 'provider_webhook', 'replicate'),
        'unsubmitted' => createAttempt($request, 1, GenerationStatus::Failed, null, null, false, 'provider_webhook', 'replicate'),
        default => createAttempt($request, 1, GenerationStatus::Failed, null, null, false, 'provider_webhook', 'replicate'),
    };
    $first = $request->attempts()->where('attempt_number', 1)->firstOrFail();

    if (in_array($case, ['unfinished_pair', 'unsubmitted', 'unsubmitted_pair'], true)) {
        $first->update(['superseded_at' => now('UTC')]);
        createAttempt($request, 2, $case === 'unfinished_pair' ? GenerationStatus::Processing : GenerationStatus::Failed, null, null, $case !== 'unsubmitted_pair', $case === 'unfinished_pair' ? null : 'provider_webhook', 'replicate');
    }

    if ($case === 'non_terminal') {
        $request->update(['status' => GenerationStatus::Accepted]);
    } else {
        $request->update(['status' => GenerationStatus::Failed, 'completed_at' => now('UTC')]);
    }

    $frozen = markPolicyFrozen($request->fresh(), [(string) $first->getKey()]);

    expect($policy->resolveCustomerCharge($frozen))->toBeNull();
})->with([
    'non_terminal' => ['non_terminal'],
    'single' => ['single'],
    'unfinished_pair' => ['unfinished_pair'],
    'unsubmitted_pair' => ['unsubmitted_pair'],
]);

it('resolves the frozen charge through a preloaded attempts relation', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request] = eligiblePinnedRequest($company, $project, $apiKey, $workspace);
    app(FallbackBillingPolicy::class)->freezeIfEligible($request->fresh());

    $loaded = $request->fresh()->load('attempts');
    expect($loaded->relationLoaded('attempts'))->toBeTrue();

    $charge = app(FallbackBillingPolicy::class)->resolveCustomerCharge($loaded);
    expect($charge)->not->toBeNull()
        ->and($charge['amount'])->toBe('0.040000000000')
        ->and($charge['attempts_total'])->toBe(2);
});

it('settles priced zero fallbacks without charging for confirmed failures', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $attempt1 = createAttempt($request, 1, GenerationStatus::Failed, 0, 'USD', true, null, 'replicate', 'replicate_error');
    $attempt1->update(['superseded_at' => now('UTC')]);
    createAttempt($request, 2, GenerationStatus::Failed, null, null, true, 'provider_webhook', 'replicate', 'replicate_error');
    $request->update(['status' => GenerationStatus::Failed, 'completed_at' => now('UTC')]);

    app(FallbackBillingPolicy::class)->freezeIfEligible($request->fresh());

    $charge = app(FallbackBillingPolicy::class)->resolveCustomerCharge($request->fresh());
    expect(fallbackPolicyFrozenPin($request)['absorption_frozen'] ?? null)->toBeTrue()
        ->and($charge)->not->toBeNull()
        ->and($charge['amount'])->toBe('0.000000000000')
        ->and($charge['priced_attempts'])->toBe(1)
        ->and($charge['absorbed_unknown_failed_attempts'])->toBe(1);
});

it('never retroactively absorbs late unsupported prices and fails closed on late invalid currencies', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request, $attempt1, $attempt2] = eligiblePinnedRequest($company, $project, $apiKey, $workspace);
    $request->update(['price_amount_micros' => 40000, 'price_currency' => 'USD', 'price_source' => 'provider_reported']);
    app(MediaBillingAggregateService::class)->reconcile($request->fresh());
    expect($ledger->walletSnapshot((string) $company->getKey())->balance)->toBe('0.960000000000');

    $attempt1->update(['price_amount_micros' => 25000, 'price_currency' => 'JPY', 'price_source' => 'provider_reported']);
    app(MediaBillingAggregateService::class)->reconcile($request->fresh());
    $charge = app(FallbackBillingPolicy::class)->resolveCustomerCharge($request->fresh());
    expect($ledger->walletSnapshot((string) $company->getKey())->balance)->toBe('0.960000000000')
        ->and($charge)->not->toBeNull()
        ->and($charge['amount'])->toBe('0.040000000000');

    $attempt2->update(['price_currency' => 'JPY']);
    expect(app(FallbackBillingPolicy::class)->resolveCustomerCharge($request->fresh()))->toBeNull();
});

it('leaves legacy unmarked generations untouched and never adds a policy pin', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    [$legacy, $legacyReservation] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace, '0.200000000000', false);
    $attempt1 = createAttempt($legacy, 1, GenerationStatus::Failed, null, null, true, 'provider_webhook', 'replicate');
    $attempt1->update(['superseded_at' => now('UTC')]);
    createAttempt($legacy, 2, GenerationStatus::Succeeded, 40000, 'USD', true, null, 'replicate');
    $legacy->update(['status' => GenerationStatus::Succeeded, 'completed_at' => now('UTC')]);

    app(MediaBillingAggregateService::class)->reconcile($legacy->fresh());

    $sourceAggregate = MediaBillingAggregate::query()->where('project_id', $project->getKey())->firstOrFail();
    expect(BillingReservation::query()->whereKey($legacyReservation->id)->firstOrFail()->status)->toBe(BillingReservation::STATUS_UNKNOWN)
        ->and($legacy->fresh()->price_breakdown)->toBeNull()
        ->and(app(FallbackBillingPolicy::class)->resolveCustomerCharge($legacy->fresh()))->toBeNull()
        ->and($sourceAggregate->unknown_observations)->toBe(1)
        ->and($sourceAggregate->priced_observations)->toBe(0);
});

it('fails closed for malformed or unsupported policy pins without adding a pin', function (string $case): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request, $reservation] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace, '0.200000000000', true);
    $pin = match ($case) {
        'empty' => [],
        'null_version' => ['version' => null],
        default => 'bogus-pin',
    };
    $request->update(['price_breakdown' => [FallbackBillingPolicy::POLICY_KEY => $pin]]);
    $attempt1 = createAttempt($request, 1, GenerationStatus::Failed, null, null, true, 'provider_webhook', 'replicate');
    $attempt1->update(['superseded_at' => now('UTC')]);
    createAttempt($request, 2, GenerationStatus::Succeeded, 40000, 'USD', true, null, 'replicate');
    $request->update(['status' => GenerationStatus::Succeeded, 'completed_at' => now('UTC')]);

    app(MediaBillingAggregateService::class)->reconcile($request->fresh());

    expect(BillingReservation::query()->whereKey($reservation->id)->firstOrFail()->status)->toBe(BillingReservation::STATUS_UNKNOWN)
        ->and($request->fresh()->price_breakdown[FallbackBillingPolicy::POLICY_KEY])->toBe($pin)
        ->and(app(FallbackBillingPolicy::class)->resolveCustomerCharge($request->fresh()))->toBeNull();
})->with([
    'empty' => ['empty'],
    'null_version' => ['null_version'],
    'string' => ['string'],
]);

it('requires a provider failure marker before absorbing an unpriced failure', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request, $reservation] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $attempt1 = createAttempt($request, 1, GenerationStatus::Failed, null, null, true, null, 'replicate', 'provider_429');
    $attempt1->update(['superseded_at' => now('UTC')]);
    createAttempt($request, 2, GenerationStatus::Succeeded, 40000, 'USD', true, null, 'replicate');
    $request->update(['status' => GenerationStatus::Succeeded, 'completed_at' => now('UTC')]);

    app(MediaBillingAggregateService::class)->reconcile($request->fresh());

    expect(BillingReservation::query()->whereKey($reservation->id)->firstOrFail()->status)->toBe(BillingReservation::STATUS_UNKNOWN)
        ->and(fallbackPolicyFrozenPin($request)['absorption_frozen'] ?? null)->not->toBeTrue();
});

it('renders the frozen customer charge as a pure read with no writes', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request, $attempt1] = eligiblePinnedRequest($company, $project, $apiKey, $workspace);
    $frozen = markPolicyFrozen($request->fresh(), [(string) $attempt1->getKey()]);

    DB::enableQueryLog();
    DB::flushQueryLog();
    $resource = (new ImageGenerationStatusResource($frozen))->response()->getData(true)['data'];
    $queries = DB::getQueryLog();
    DB::disableQueryLog();

    $writeQueries = array_filter($queries, fn (array $q): bool => preg_match('/^\s*(insert|update|delete)\b/i', $q['query']) === 1);
    expect($writeQueries)->toBe([])
        ->and($resource['billing']['customer_charge']['amount'])->toBe('0.040000000000');
});

it('does not freeze generations without a retention deadline', function (): void {
    $missing = new ImageGenerationRequestRecord;
    $missing->id = 'igr_'.(string) Str::ulid();
    $missing->price_breakdown = [FallbackBillingPolicy::POLICY_KEY => FallbackBillingPolicy::initialPin()];
    $missing->expires_at = null;

    app(FallbackBillingPolicy::class)->freezeIfEligible($missing);

    expect($missing->exists)->toBeFalse();
});

it('settles a legacy unmarked generation by attempt id without a policy pin', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    [$legacy, $reservation] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace, '0.200000000000', false);
    $attempt1 = createAttempt($legacy, 1, GenerationStatus::Failed, null, null, true, null, 'openai', 'provider_429');
    $attempt1->update(['superseded_at' => now('UTC')]);
    $attempt2 = createAttempt($legacy, 2, GenerationStatus::Succeeded, 40000, 'USD', true, null, 'replicate');
    $legacy->update(['status' => GenerationStatus::Succeeded, 'completed_at' => now('UTC')]);

    $result = $ledger->settle((string) $reservation->id, null, null, (string) $attempt2->getKey());
    $settled = BillingReservation::query()->whereKey($reservation->id)->firstOrFail();

    expect($result->reservation->status)->toBe(BillingReservation::STATUS_SETTLED)
        ->and((string) $settled->settled_amount)->toBe('0.040000000000')
        ->and($ledger->walletSnapshot((string) $company->getKey())->balance)->toBe('0.960000000000');
});

it('exposes result, error, files, usage, cost, and idempotency fields in the status resource', function (): void {
    $record = new ImageGenerationRequestRecord;
    $record->model = 'google/nano-banana-2';
    $record->status = GenerationStatus::Succeeded;
    $record->result_payload = ['images' => [['url' => 'https://example.com/image.png']]];
    $record->error_payload = ['code' => 'provider_429'];
    $record->result_files = [
        ['artifact_id' => 'art_1', 'mime_type' => 'image/png', 'size' => 123, 'download_url' => 'https://example.com/download'],
        ['mime_type' => null, 'download_url' => null],
    ];
    $record->billing_contribution_provenance = 'priced';
    $record->billing_contribution_amount = '0.040000000000';
    $record->billing_contribution_currency = 'USD';
    $record->billing_contribution_category = 'image_generation';
    $record->price_amount_micros = 40000;
    $record->price_currency = 'USD';
    $record->price_source = 'provider_reported';
    $record->usage = ['prompt_tokens' => 3];
    $record->cost_usd = '0.04';
    $record->duration_ms = 123;
    $record->idempotency_key_hash = str_repeat('a', 64);

    $data = (new ImageGenerationStatusResource($record))->response()->getData(true)['data'];

    expect($data['result'])->toBe(['images' => [['url' => 'https://example.com/image.png']]])
        ->and($data['error'])->toBe(['code' => 'provider_429'])
        ->and($data['files'][0])->toBe(['artifact_id' => 'art_1', 'mime_type' => 'image/png', 'size' => 123, 'download_url' => 'https://example.com/download'])
        ->and($data['files'][1])->toBe([])
        ->and($data['price']['currency'])->toBe('USD')
        ->and($data['usage'])->toBe(['prompt_tokens' => 3])
        ->and($data['cost_usd'])->toBe(0.04)
        ->and($data['duration_ms'])->toBe(123)
        ->and($data['idempotency_key_hash'])->toBe(str_repeat('a', 64));
});

it('keeps completed FAL result fetch 500 and empty image URLs as unresolved holds with no customer charge', function (string $scenario): void {
    config()->set('services.fal.api_key', 'test-fal-key');
    config()->set('services.fal.base_url', 'https://queue.fal.run');

    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request, $reservation] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $request->update([
        'provider' => 'fal',
        'model' => 'google/nano-banana-2',
        'provider_driver' => FalProviderDriver::class,
        'model_driver' => FalNanoBanana2::class,
        'provider_job_id' => 'fal-job-'.$scenario,
        'status' => GenerationStatus::Submitted,
        'submitted_at' => now('UTC'),
        'allowed_providers' => ['fal', 'replicate'],
    ]);

    $attempt1 = ImageGenerationAttemptRecord::query()->create([
        'request_id' => (string) $request->getKey(),
        'attempt_number' => 1,
        'provider' => 'fal',
        'model' => 'fal/google/nano-banana-2',
        'canonical_model' => 'google/nano-banana-2',
        'provider_driver' => FalProviderDriver::class,
        'model_driver' => FalNanoBanana2::class,
        'provider_job_id' => 'fal-job-'.$scenario,
        'callback_token' => $request->callback_token,
        'status' => GenerationStatus::Submitted,
        'submitted_at' => now('UTC'),
        'request_payload' => ['model' => 'google/nano-banana-2', 'prompt' => 'A private prompt'],
        'effective_payload' => ['prompt' => 'A private prompt'],
    ]);
    $request->update(['current_attempt_id' => (string) $attempt1->getKey()]);

    Closure::bind(function (): void {
        $this->stubCallbacks = collect();
    }, Http::getFacadeRoot(), HttpClientFactory::class)();

    if ($scenario === 'result_500') {
        Http::fake([
            'queue.fal.run/fal-ai/nano-banana-2/requests/fal-job-result_500/status' => Http::response([
                'request_id' => 'fal-job-result_500',
                'status' => 'COMPLETED',
            ], 200),
            'queue.fal.run/fal-ai/nano-banana-2/requests/fal-job-result_500' => Http::response('', 500),
        ]);
    } else {
        Http::fake([
            'queue.fal.run/fal-ai/nano-banana-2/requests/fal-job-empty_urls/status' => Http::response([
                'request_id' => 'fal-job-empty_urls',
                'status' => 'COMPLETED',
            ], 200),
            'queue.fal.run/fal-ai/nano-banana-2/requests/fal-job-empty_urls' => Http::response([
                'request_id' => 'fal-job-empty_urls',
                'status' => 'COMPLETED',
                'images' => [],
            ], 200),
        ]);
    }

    Queue::fake();

    (new PollImageGenerationRequest((string) $request->getKey()))->handle(
        app(ProviderRegistry::class),
        app(ProviderDispatcher::class),
        app(StateTransitionService::class),
        app(ResultFinalizer::class),
        app(FallbackOrchestrator::class),
        app(ProviderEventRecorder::class),
    );

    $attempt1->refresh();
    expect($attempt1->status)->toBe(GenerationStatus::Failed)
        ->and($attempt1->error_code)->toBe('fal_error')
        ->and(FallbackBillingPolicy::isAttemptConfirmedFailure($attempt1))->toBeFalse()
        ->and($attempt1->price_breakdown)->not->toHaveKey(FallbackBillingPolicy::POLICY_KEY);

    $attempt1->update(['superseded_at' => now('UTC')]);
    $attempt2 = createAttempt($request->fresh(), 2, GenerationStatus::Succeeded, 40000, 'USD', true, null, 'replicate');
    $request->update([
        'current_attempt_id' => (string) $attempt2->getKey(),
        'status' => GenerationStatus::Succeeded,
        'completed_at' => now('UTC'),
        'billing_contribution_provenance' => 'unknown',
    ]);

    app(FallbackBillingPolicy::class)->freezeIfEligible($request->fresh());

    $freshRequest = $request->fresh();
    expect(app(FallbackBillingPolicy::class)->resolveCustomerCharge($freshRequest))->toBeNull()
        ->and($freshRequest->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['absorption_frozen'] ?? false)->toBeFalse()
        ->and(BillingReservation::query()->whereKey($reservation->id)->firstOrFail()->status)->toBe(BillingReservation::STATUS_UNKNOWN)
        ->and($ledger->walletSnapshot((string) $company->getKey())->available)->toBe('0.800000000000');
})->with(['result_500', 'empty_urls']);

it('absorbs genuine upstream FAL ERROR poll with winning priced fallback', function (): void {
    config()->set('services.fal.api_key', 'test-fal-key');
    config()->set('services.fal.base_url', 'https://queue.fal.run');

    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request, $reservation] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $request->update([
        'provider' => 'fal',
        'model' => 'google/nano-banana-2',
        'provider_driver' => FalProviderDriver::class,
        'model_driver' => FalNanoBanana2::class,
        'provider_job_id' => 'fal-job-genuine-err',
        'status' => GenerationStatus::Submitted,
        'submitted_at' => now('UTC'),
    ]);

    $attempt1 = ImageGenerationAttemptRecord::query()->create([
        'request_id' => (string) $request->getKey(),
        'attempt_number' => 1,
        'provider' => 'fal',
        'model' => 'fal/google/nano-banana-2',
        'canonical_model' => 'google/nano-banana-2',
        'provider_driver' => FalProviderDriver::class,
        'model_driver' => FalNanoBanana2::class,
        'provider_job_id' => 'fal-job-genuine-err',
        'callback_token' => $request->callback_token,
        'status' => GenerationStatus::Submitted,
        'submitted_at' => now('UTC'),
        'request_payload' => ['model' => 'google/nano-banana-2', 'prompt' => 'A private prompt'],
        'effective_payload' => ['prompt' => 'A private prompt'],
    ]);
    $request->update(['current_attempt_id' => (string) $attempt1->getKey()]);

    Closure::bind(function (): void {
        $this->stubCallbacks = collect();
    }, Http::getFacadeRoot(), HttpClientFactory::class)();

    Http::fake([
        'queue.fal.run/fal-ai/nano-banana-2/requests/fal-job-genuine-err/status' => Http::response([
            'request_id' => 'fal-job-genuine-err',
            'status' => 'ERROR',
            'error' => 'upstream_model_failure',
        ], 200),
    ]);

    Queue::fake();

    (new PollImageGenerationRequest((string) $request->getKey()))->handle(
        app(ProviderRegistry::class),
        app(ProviderDispatcher::class),
        app(StateTransitionService::class),
        app(ResultFinalizer::class),
        app(FallbackOrchestrator::class),
        app(ProviderEventRecorder::class),
    );

    $attempt1->refresh();
    expect($attempt1->status)->toBe(GenerationStatus::Failed)
        ->and(FallbackBillingPolicy::isAttemptConfirmedFailure($attempt1))->toBeTrue()
        ->and($attempt1->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['certainty_origin'])->toBe('provider_poll');

    $attempt1->update(['superseded_at' => now('UTC')]);
    createAttempt($request->fresh(), 2, GenerationStatus::Succeeded, 40000, 'USD', true, null, 'replicate');
    $request->update([
        'status' => GenerationStatus::Succeeded,
        'completed_at' => now('UTC'),
        'billing_contribution_provenance' => 'unknown',
    ]);

    app(FallbackBillingPolicy::class)->freezeIfEligible($request->fresh());
    $charge = app(FallbackBillingPolicy::class)->resolveCustomerCharge($request->fresh());

    expect($charge)->not->toBeNull()
        ->and($charge['amount'])->toBe('0.040000000000')
        ->and($charge['absorbed_unknown_failed_attempts'])->toBe(1)
        ->and($charge['priced_attempts'])->toBe(1);
});

it('charges full verified sum when BFL fails with explicit reported cost in poll/webhook and submit paths', function (string $path): void {
    config()->set('app.url', 'https://example.com');
    config()->set('services.black_forest_labs.api_key', 'test-bfl-key');
    config()->set('services.black_forest_labs.webhook_secret', 'test-bfl-secret');
    config()->set('services.black_forest_labs.base_url', 'https://api.bfl.ai/v1');

    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request, $reservation] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $request->update([
        'provider' => 'black-forest-labs',
        'model' => 'flux/flux-2-max',
        'provider_driver' => BlackForestLabsProviderDriver::class,
        'model_driver' => Flux2Max::class,
        'status' => GenerationStatus::Accepted,
        'allowed_providers' => ['black-forest-labs', 'replicate'],
    ]);

    $attempt1 = ImageGenerationAttemptRecord::query()->create([
        'request_id' => (string) $request->getKey(),
        'attempt_number' => 1,
        'provider' => 'black-forest-labs',
        'model' => 'black-forest-labs/flux/flux-2-max',
        'canonical_model' => 'flux/flux-2-max',
        'provider_driver' => BlackForestLabsProviderDriver::class,
        'model_driver' => Flux2Max::class,
        'callback_token' => $request->callback_token,
        'status' => $path === 'submit' ? GenerationStatus::Accepted : GenerationStatus::Submitted,
        'submitted_at' => $path === 'submit' ? null : now('UTC'),
        'request_payload' => ['model' => 'flux/flux-2-max', 'prompt' => 'A private prompt', 'webhook_url' => 'https://example.com/webhook'],
        'effective_payload' => ['prompt' => 'A private prompt'],
    ]);
    $request->update(['current_attempt_id' => (string) $attempt1->getKey()]);

    Queue::fake();

    if ($path === 'submit') {
        Closure::bind(function (): void {
            $this->stubCallbacks = collect();
        }, Http::getFacadeRoot(), HttpClientFactory::class)();
        Http::fake([
            'api.bfl.ai/*' => Http::response([
                'id' => 'bfl-submit-fail-cost',
                'status' => 'Error',
                'cost' => 4.5,
            ], 200),
        ]);

        (new SubmitSynchronousImageGeneration((string) $request->getKey(), (string) $attempt1->getKey()))->handle(
            app(ProviderRegistry::class),
            app(DtoRehydrationHelper::class),
            app(ResultFinalizer::class),
            app(FallbackOrchestrator::class),
            app(StateTransitionService::class),
            app(ProviderEventRecorder::class),
        );
    } else {
        app(ProviderWebhookProcessor::class)->process($attempt1, [
            'id' => 'bfl-webhook-fail-cost',
            'status' => 'Error',
            'cost' => 4.5,
        ]);
    }

    $attempt1->refresh();
    expect($attempt1->status)->toBe(GenerationStatus::Failed)
        ->and((int) $attempt1->price_amount_micros)->toBe(45_000)
        ->and($attempt1->price_currency)->toBe('USD')
        ->and($attempt1->price_source)->toBe('provider');

    $attempt1->update(['superseded_at' => now('UTC')]);
    $attempt2 = createAttempt($request->fresh(), 2, GenerationStatus::Succeeded, 40_000, 'USD', true, null, 'replicate');
    $request->update([
        'current_attempt_id' => (string) $attempt2->getKey(),
        'status' => GenerationStatus::Succeeded,
        'completed_at' => now('UTC'),
        'submitted_at' => now('UTC'),
    ]);

    app(FallbackBillingPolicy::class)->freezeIfEligible($request->fresh());

    expect(app(FallbackBillingPolicy::class)->resolveCustomerCharge($request->fresh()))->toBeNull();

    $request->update([
        'price_amount_micros' => 85_000,
        'price_currency' => 'USD',
        'price_source' => 'provider',
        'billing_contribution_provenance' => 'priced',
    ]);

    $settled = $ledger->settle((string) $reservation->id, '0.085000000000', 'USD');
    $settledRecord = BillingReservation::query()->whereKey($reservation->id)->firstOrFail();

    expect($settled->reservation->status)->toBe(BillingReservation::STATUS_SETTLED)
        ->and((string) $settledRecord->settled_amount)->toBe('0.085000000000')
        ->and($ledger->walletSnapshot((string) $company->getKey())->balance)->toBe('0.915000000000');
})->with(['submit', 'webhook']);

it('includes BFL failed reported cost in verified sum when a separate unpriced attempt is absorbed, and absorbs BFL failure without cost', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    [$requestWithCost] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $bflPricedFail = ImageGenerationAttemptRecord::query()->create([
        'request_id' => (string) $requestWithCost->getKey(),
        'attempt_number' => 1,
        'provider' => 'black-forest-labs',
        'model' => 'black-forest-labs/flux/flux-2-max',
        'canonical_model' => 'flux/flux-2-max',
        'provider_driver' => BlackForestLabsProviderDriver::class,
        'model_driver' => Flux2Max::class,
        'callback_token' => $requestWithCost->callback_token,
        'status' => GenerationStatus::Submitted,
        'submitted_at' => now('UTC'),
        'request_payload' => ['model' => 'flux/flux-2-max', 'prompt' => 'A private prompt'],
        'effective_payload' => ['prompt' => 'A private prompt'],
    ]);
    app(ProviderWebhookProcessor::class)->process($bflPricedFail, [
        'id' => 'bfl-priced-fail',
        'status' => 'Error',
        'cost' => 4.5,
    ]);
    $bflPricedFail->refresh();
    $bflPricedFail->update(['superseded_at' => now('UTC')]);

    $unpricedFail = createAttempt($requestWithCost, 2, GenerationStatus::Failed, null, null, true, 'provider_webhook', 'replicate', 'replicate_error');
    $unpricedFail->update(['superseded_at' => now('UTC')]);
    createAttempt($requestWithCost, 3, GenerationStatus::Succeeded, 40_000, 'USD', true, null, 'replicate');
    $requestWithCost->update([
        'status' => GenerationStatus::Succeeded,
        'completed_at' => now('UTC'),
        'submitted_at' => now('UTC'),
        'billing_contribution_provenance' => 'unknown',
    ]);

    app(FallbackBillingPolicy::class)->freezeIfEligible($requestWithCost->fresh());
    $charge = app(FallbackBillingPolicy::class)->resolveCustomerCharge($requestWithCost->fresh());

    expect($charge)->not->toBeNull()
        ->and($charge['amount'])->toBe('0.085000000000')
        ->and($charge['priced_attempts'])->toBe(2)
        ->and($charge['absorbed_unknown_failed_attempts'])->toBe(1);

    [$requestNoCost] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $bflUnpricedFail = ImageGenerationAttemptRecord::query()->create([
        'request_id' => (string) $requestNoCost->getKey(),
        'attempt_number' => 1,
        'provider' => 'black-forest-labs',
        'model' => 'black-forest-labs/flux/flux-2-max',
        'canonical_model' => 'flux/flux-2-max',
        'provider_driver' => BlackForestLabsProviderDriver::class,
        'model_driver' => Flux2Max::class,
        'callback_token' => $requestNoCost->callback_token,
        'status' => GenerationStatus::Submitted,
        'submitted_at' => now('UTC'),
        'request_payload' => ['model' => 'flux/flux-2-max', 'prompt' => 'A private prompt'],
        'effective_payload' => ['prompt' => 'A private prompt'],
    ]);
    app(ProviderWebhookProcessor::class)->process($bflUnpricedFail, [
        'id' => 'bfl-unpriced-fail',
        'status' => 'Error',
    ]);
    $bflUnpricedFail->refresh();
    $bflUnpricedFail->update(['superseded_at' => now('UTC')]);
    createAttempt($requestNoCost, 2, GenerationStatus::Succeeded, 40_000, 'USD', true, null, 'replicate');
    $requestNoCost->update([
        'status' => GenerationStatus::Succeeded,
        'completed_at' => now('UTC'),
        'submitted_at' => now('UTC'),
        'billing_contribution_provenance' => 'unknown',
    ]);

    app(FallbackBillingPolicy::class)->freezeIfEligible($requestNoCost->fresh());
    $noCostCharge = app(FallbackBillingPolicy::class)->resolveCustomerCharge($requestNoCost->fresh());

    expect($bflUnpricedFail->price_amount_micros)->toBeNull()
        ->and(FallbackBillingPolicy::isAttemptConfirmedFailure($bflUnpricedFail))->toBeTrue()
        ->and($noCostCharge)->not->toBeNull()
        ->and($noCostCharge['amount'])->toBe('0.040000000000')
        ->and($noCostCharge['priced_attempts'])->toBe(1)
        ->and($noCostCharge['absorbed_unknown_failed_attempts'])->toBe(1);
});

it('treats BFL failure with explicit cost 0 as priced known 0 and rejects malformed or unsupported cost', function (): void {
    $driver = app(Flux2Max::class);
    $record = new ImageGenerationRequestRecord;
    $record->model = 'black-forest-labs/flux/flux-2-max';
    $record->request_payload = ['prompt' => 'A private prompt'];

    $zeroUpdate = $driver->interpretLifecyclePayload([
        'id' => 'bfl-zero',
        'status' => 'Error',
        'cost' => 0,
    ], $record);

    expect($zeroUpdate->status)->toBe(GenerationStatus::Failed)
        ->and($zeroUpdate->providerConfirmedFailure)->toBeTrue()
        ->and($zeroUpdate->priceEvidenceRejected)->toBeFalse()
        ->and($zeroUpdate->price?->amountMicros)->toBe(0)
        ->and($zeroUpdate->price?->currency)->toBe('USD');

    foreach ([
        ['cost' => -2.5],
        ['cost' => 'bad'],
        ['cost' => true],
        ['cost' => INF],
        ['cost' => 3.0, 'currency' => 'JPY'],
        ['cost' => 3.0, 'currency' => 'EUR'],
        ['currency' => 'JPY'],
    ] as $invalid) {
        $invalidUpdate = $driver->interpretLifecyclePayload([
            'id' => 'bfl-invalid',
            'status' => 'Error',
            ...$invalid,
        ], $record);

        expect($invalidUpdate->status)->toBe(GenerationStatus::Failed)
            ->and($invalidUpdate->providerConfirmedFailure)->toBeTrue()
            ->and($invalidUpdate->priceEvidenceRejected)->toBeTrue()
            ->and($invalidUpdate->price)->toBeNull();
    }
});

it('fails closed without absorbing when BFL fails with unsupported JPY or EUR cost via submit and webhook/poll paths', function (string $path, string $currency): void {
    config()->set('billing.enabled', true);
    config()->set('app.url', 'https://example.com');
    config()->set('services.black_forest_labs.api_key', 'test-bfl-key');
    config()->set('services.black_forest_labs.webhook_secret', 'test-bfl-secret');
    config()->set('services.black_forest_labs.base_url', 'https://api.bfl.ai/v1');

    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request, $reservation] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $request->update([
        'provider' => 'black-forest-labs',
        'model' => 'flux/flux-2-max',
        'provider_driver' => BlackForestLabsProviderDriver::class,
        'model_driver' => Flux2Max::class,
        'status' => GenerationStatus::Accepted,
        'allowed_providers' => ['black-forest-labs', 'replicate'],
    ]);

    $attempt1 = ImageGenerationAttemptRecord::query()->create([
        'request_id' => (string) $request->getKey(),
        'attempt_number' => 1,
        'provider' => 'black-forest-labs',
        'model' => 'black-forest-labs/flux/flux-2-max',
        'canonical_model' => 'flux/flux-2-max',
        'provider_driver' => BlackForestLabsProviderDriver::class,
        'model_driver' => Flux2Max::class,
        'callback_token' => $request->callback_token,
        'status' => $path === 'submit' ? GenerationStatus::Accepted : GenerationStatus::Submitted,
        'submitted_at' => $path === 'submit' ? null : now('UTC'),
        'request_payload' => ['model' => 'flux/flux-2-max', 'prompt' => 'A private prompt', 'webhook_url' => 'https://example.com/webhook'],
        'effective_payload' => ['prompt' => 'A private prompt'],
    ]);
    $request->update(['current_attempt_id' => (string) $attempt1->getKey()]);

    Queue::fake();

    if ($path === 'submit') {
        Closure::bind(function (): void {
            $this->stubCallbacks = collect();
        }, Http::getFacadeRoot(), HttpClientFactory::class)();
        Http::fake([
            'api.bfl.ai/*' => Http::response([
                'id' => 'bfl-submit-fail-unsupported',
                'status' => 'Error',
                'cost' => 3.0,
                'currency' => $currency,
            ], 200),
        ]);

        (new SubmitSynchronousImageGeneration((string) $request->getKey(), (string) $attempt1->getKey()))->handle(
            app(ProviderRegistry::class),
            app(DtoRehydrationHelper::class),
            app(ResultFinalizer::class),
            app(FallbackOrchestrator::class),
            app(StateTransitionService::class),
            app(ProviderEventRecorder::class),
        );
    } else {
        app(ProviderWebhookProcessor::class)->process($attempt1, [
            'id' => 'bfl-webhook-fail-unsupported',
            'status' => 'Error',
            'cost' => 3.0,
            'currency' => $currency,
        ]);
    }

    $attempt1->refresh();
    expect($attempt1->status)->toBe(GenerationStatus::Failed)
        ->and($attempt1->price_amount_micros)->toBeNull()
        ->and($attempt1->price_currency)->toBeNull()
        ->and($attempt1->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['provider_confirmed_failure'] ?? null)->toBeTrue()
        ->and($attempt1->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['price_evidence_rejected'] ?? null)->toBeTrue()
        ->and(FallbackBillingPolicy::isAttemptConfirmedFailure($attempt1))->toBeFalse();

    $attempt1->update(['superseded_at' => now('UTC')]);
    $attempt2 = createAttempt($request->fresh(), 2, GenerationStatus::Succeeded, 40_000, 'USD', true, null, 'replicate');
    $request->update([
        'current_attempt_id' => (string) $attempt2->getKey(),
        'submitted_at' => now('UTC'),
    ]);

    app(ResultFinalizer::class)->finalizeRequestFromAttempt($request->fresh(), $attempt2->fresh());

    $freshRequest = $request->fresh();
    $freshReservation = BillingReservation::query()->whereKey($reservation->id)->firstOrFail();
    $wallet = $ledger->walletSnapshot((string) $company->getKey());
    $resource = (new ImageGenerationStatusResource($freshRequest))->toArray(Request::create('/api/v1/images/generations/'.$freshRequest->getKey(), 'GET'));

    expect($freshRequest->billing_contribution_provenance)->toBe('unknown')
        ->and($freshRequest->billing_contribution_currency)->toBe('XXX')
        ->and(app(FallbackBillingPolicy::class)->resolveCustomerCharge($freshRequest))->toBeNull()
        ->and(array_key_exists('customer_charge', $resource['billing'] ?? []))->toBeFalse()
        ->and($freshReservation->status)->toBe(BillingReservation::STATUS_UNKNOWN)
        ->and((string) $wallet->balance)->toBe('1.000000000000')
        ->and((string) $wallet->reserved)->toBe('0.200000000000');
})->with([
    'submit_jpy' => ['submit', 'JPY'],
    'webhook_jpy' => ['webhook', 'JPY'],
    'submit_eur' => ['submit', 'EUR'],
    'webhook_eur' => ['webhook', 'EUR'],
]);

it('retains unsettled BFL ACK valid quote across confirmed costless failure, absorbs per policy, and settles wallet and caps accurately', function (): void {
    config()->set('billing.enabled', true);
    config()->set('app.url', 'https://example.com');
    config()->set('services.black_forest_labs.api_key', 'test-bfl-key');
    config()->set('services.black_forest_labs.webhook_secret', 'test-bfl-secret');
    config()->set('services.black_forest_labs.base_url', 'https://api.bfl.ai/v1');

    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));
    $ledger->setLimit((string) $project->getKey(), null, '0.500000000000', null, $admin);
    $ledger->setLimit((string) $project->getKey(), (string) $apiKey->getKey(), '0.400000000000', null, $admin);

    [$request, $reservation] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $request->update([
        'provider' => 'black-forest-labs',
        'model' => 'flux/flux-2-max',
        'provider_driver' => BlackForestLabsProviderDriver::class,
        'model_driver' => Flux2Max::class,
        'status' => GenerationStatus::Accepted,
        'allowed_providers' => ['black-forest-labs', 'replicate'],
    ]);

    $attempt1 = ImageGenerationAttemptRecord::query()->create([
        'request_id' => (string) $request->getKey(),
        'attempt_number' => 1,
        'provider' => 'black-forest-labs',
        'model' => 'black-forest-labs/flux/flux-2-max',
        'canonical_model' => 'flux/flux-2-max',
        'provider_driver' => BlackForestLabsProviderDriver::class,
        'model_driver' => Flux2Max::class,
        'callback_token' => $request->callback_token,
        'status' => GenerationStatus::Accepted,
        'request_payload' => ['model' => 'flux/flux-2-max', 'prompt' => 'A private prompt', 'webhook_url' => 'https://example.com/webhook'],
        'effective_payload' => ['prompt' => 'A private prompt'],
    ]);
    $request->update(['current_attempt_id' => (string) $attempt1->getKey()]);

    Queue::fake();
    Closure::bind(function (): void {
        $this->stubCallbacks = collect();
    }, Http::getFacadeRoot(), HttpClientFactory::class)();
    Http::fake([
        'api.bfl.ai/*' => Http::response([
            'id' => 'bfl-ack-quote',
            'status' => 'Pending',
            'cost' => 3.0,
        ], 200),
    ]);

    (new SubmitSynchronousImageGeneration((string) $request->getKey(), (string) $attempt1->getKey()))->handle(
        app(ProviderRegistry::class),
        app(DtoRehydrationHelper::class),
        app(ResultFinalizer::class),
        app(FallbackOrchestrator::class),
        app(StateTransitionService::class),
        app(ProviderEventRecorder::class),
    );

    $attempt1->refresh();
    expect($attempt1->status)->toBe(GenerationStatus::Queued)
        ->and($attempt1->price_amount_micros)->toBeNull()
        ->and($attempt1->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['price_observation'] ?? null)->toBe([
            'stage' => 'submit_ack',
            'settled' => false,
            'rejected' => false,
            'rejection_reason' => null,
            'amount_micros' => 30_000,
        ]);

    $modelDriver = app(Flux2Max::class);
    $lifecycle = $modelDriver->interpretLifecyclePayload([
        'id' => 'bfl-ack-quote',
        'status' => 'Error',
    ], $request->fresh())->withFailureCertaintyOrigin('provider_webhook');

    $attempt1 = app(ResultFinalizer::class)->finalizeAttempt($attempt1, $lifecycle);

    $attempt1->refresh();
    expect($attempt1->status)->toBe(GenerationStatus::Failed)
        ->and($attempt1->price_amount_micros)->toBeNull()
        ->and($attempt1->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['provider_confirmed_failure'] ?? null)->toBeTrue()
        ->and($attempt1->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['price_observation']['settled'] ?? null)->toBeFalse()
        ->and($attempt1->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['price_observation']['amount_micros'] ?? null)->toBe(30_000)
        ->and(FallbackBillingPolicy::isAttemptConfirmedFailure($attempt1))->toBeTrue();

    $attempt1->update(['superseded_at' => now('UTC')]);
    $attempt2 = createAttempt($request->fresh(), 2, GenerationStatus::Succeeded, 40_000, 'USD', true, null, 'replicate');
    $request->update([
        'current_attempt_id' => (string) $attempt2->getKey(),
        'submitted_at' => now('UTC'),
    ]);

    app(ResultFinalizer::class)->finalizeRequestFromAttempt($request->fresh(), $attempt2->fresh());

    $freshRequest = $request->fresh();
    $freshReservation = BillingReservation::query()->whereKey($reservation->id)->firstOrFail();
    $wallet = $ledger->walletSnapshot((string) $company->getKey());
    $projectLimit = $ledger->getLimit((string) $project->getKey(), null, $admin);
    $keyLimit = $ledger->getLimit((string) $project->getKey(), (string) $apiKey->getKey(), $admin);
    $resource = (new ImageGenerationStatusResource($freshRequest))->toArray(Request::create('/api/v1/images/generations/'.$freshRequest->getKey(), 'GET'));

    expect($freshRequest->billing_contribution_provenance)->toBe('unknown')
        ->and($freshRequest->billing_contribution_currency)->toBe('XXX')
        ->and($freshReservation->status)->toBe(BillingReservation::STATUS_SETTLED)
        ->and((string) $wallet->balance)->toBe('0.960000000000')
        ->and((string) $wallet->reserved)->toBe('0.000000000000')
        ->and((string) $projectLimit->period->spent)->toBe('0.040000000000')
        ->and((string) $keyLimit->period->spent)->toBe('0.040000000000')
        ->and($resource['billing']['provenance'] ?? null)->toBe('unknown')
        ->and($resource['billing']['customer_charge']['amount'] ?? null)->toBe('0.040000000000')
        ->and($resource['billing']['customer_charge']['priced_attempts'] ?? null)->toBe(1)
        ->and($resource['billing']['customer_charge']['absorbed_unknown_failed_attempts'] ?? null)->toBe(1)
        ->and(json_encode($resource))->not->toContain('price_observation');
});

it('retains untyped BFL HTTP 4xx body cost as unsettled observation without billing supplier zero and absorbs per policy', function (): void {
    config()->set('billing.enabled', true);
    config()->set('app.url', 'https://example.com');
    config()->set('services.black_forest_labs.api_key', 'test-bfl-key');
    config()->set('services.black_forest_labs.webhook_secret', 'test-bfl-secret');
    config()->set('services.black_forest_labs.base_url', 'https://api.bfl.ai/v1');

    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request, $reservation] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $request->update([
        'provider' => 'black-forest-labs',
        'model' => 'flux/flux-2-max',
        'provider_driver' => BlackForestLabsProviderDriver::class,
        'model_driver' => Flux2Max::class,
        'status' => GenerationStatus::Accepted,
        'allowed_providers' => ['black-forest-labs', 'replicate'],
    ]);

    $attempt1 = ImageGenerationAttemptRecord::query()->create([
        'request_id' => (string) $request->getKey(),
        'attempt_number' => 1,
        'provider' => 'black-forest-labs',
        'model' => 'black-forest-labs/flux/flux-2-max',
        'canonical_model' => 'flux/flux-2-max',
        'provider_driver' => BlackForestLabsProviderDriver::class,
        'model_driver' => Flux2Max::class,
        'callback_token' => $request->callback_token,
        'status' => GenerationStatus::Accepted,
        'request_payload' => ['model' => 'flux/flux-2-max', 'prompt' => 'A private prompt', 'webhook_url' => 'https://example.com/webhook'],
        'effective_payload' => ['prompt' => 'A private prompt'],
    ]);
    $request->update(['current_attempt_id' => (string) $attempt1->getKey()]);

    Queue::fake();
    Closure::bind(function (): void {
        $this->stubCallbacks = collect();
    }, Http::getFacadeRoot(), HttpClientFactory::class)();
    Http::fake([
        'api.bfl.ai/*' => Http::response([
            'error' => 'Rate limit exceeded',
            'cost' => 2.5,
        ], 429),
    ]);

    (new SubmitSynchronousImageGeneration((string) $request->getKey(), (string) $attempt1->getKey()))->handle(
        app(ProviderRegistry::class),
        app(DtoRehydrationHelper::class),
        app(ResultFinalizer::class),
        app(FallbackOrchestrator::class),
        app(StateTransitionService::class),
        app(ProviderEventRecorder::class),
    );

    $attempt1->refresh();
    expect($attempt1->status)->toBe(GenerationStatus::Failed)
        ->and($attempt1->price_amount_micros)->toBeNull()
        ->and($attempt1->price_currency)->toBeNull()
        ->and($attempt1->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['provider_confirmed_failure'] ?? null)->toBeTrue()
        ->and($attempt1->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['certainty_origin'] ?? null)->toBe('provider_submit_4xx')
        ->and($attempt1->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['price_observation'] ?? null)->toBe([
            'stage' => 'submit_4xx',
            'settled' => false,
            'rejected' => false,
            'rejection_reason' => null,
            'amount_micros' => 25_000,
        ])
        ->and(FallbackBillingPolicy::isAttemptConfirmedFailure($attempt1))->toBeTrue();

    $attempt2 = ImageGenerationAttemptRecord::query()
        ->where('request_id', (string) $request->getKey())
        ->where('attempt_number', 2)
        ->firstOrFail();

    $attempt2->update([
        'status' => GenerationStatus::Succeeded,
        'submitted_at' => now('UTC'),
        'completed_at' => now('UTC'),
        'price_amount_micros' => 40_000,
        'price_currency' => 'USD',
        'price_source' => 'provider_reported',
    ]);
    $request->update([
        'current_attempt_id' => (string) $attempt2->getKey(),
        'submitted_at' => now('UTC'),
    ]);

    app(ResultFinalizer::class)->finalizeRequestFromAttempt($request->fresh(), $attempt2->fresh());

    $freshRequest = $request->fresh();
    $freshReservation = BillingReservation::query()->whereKey($reservation->id)->firstOrFail();

    expect($freshRequest->billing_contribution_provenance)->toBe('unknown')
        ->and($freshReservation->status)->toBe(BillingReservation::STATUS_SETTLED)
        ->and(app(FallbackBillingPolicy::class)->resolveCustomerCharge($freshRequest)['amount'] ?? null)->toBe('0.040000000000');
});

it('preserves sticky ACK rejected JPY across costless polls and blocks absorption on costless failed or costless success', function (string $terminalOutcome): void {
    config()->set('billing.enabled', true);
    config()->set('app.url', 'https://example.com');
    config()->set('services.black_forest_labs.api_key', 'test-bfl-key');
    config()->set('services.black_forest_labs.webhook_secret', 'test-bfl-secret');
    config()->set('services.black_forest_labs.base_url', 'https://api.bfl.ai/v1');

    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request, $reservation] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $request->update([
        'provider' => 'black-forest-labs',
        'model' => 'flux/flux-2-max',
        'provider_driver' => BlackForestLabsProviderDriver::class,
        'model_driver' => Flux2Max::class,
        'status' => GenerationStatus::Accepted,
        'allowed_providers' => ['replicate', 'black-forest-labs'],
    ]);

    $attempt1 = createAttempt($request, 1, GenerationStatus::Failed, null, null, true, 'provider_webhook', 'replicate');
    $attempt1->update(['superseded_at' => now('UTC')]);

    $attempt2 = ImageGenerationAttemptRecord::query()->create([
        'request_id' => (string) $request->getKey(),
        'attempt_number' => 2,
        'provider' => 'black-forest-labs',
        'model' => 'black-forest-labs/flux/flux-2-max',
        'canonical_model' => 'flux/flux-2-max',
        'provider_driver' => BlackForestLabsProviderDriver::class,
        'model_driver' => Flux2Max::class,
        'callback_token' => $request->callback_token,
        'status' => GenerationStatus::Accepted,
        'request_payload' => ['model' => 'flux/flux-2-max', 'prompt' => 'A private prompt', 'webhook_url' => 'https://example.com/webhook'],
        'effective_payload' => ['prompt' => 'A private prompt'],
    ]);
    $request->update(['current_attempt_id' => (string) $attempt2->getKey()]);

    Queue::fake();
    Storage::fake('s3');
    config()->set('filesystems.disks.s3.driver', 'local');
    Closure::bind(function (): void {
        $this->stubCallbacks = collect();
    }, Http::getFacadeRoot(), HttpClientFactory::class)();
    $tinyPng = base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', true);
    Http::fake([
        'api.bfl.ai/*' => Http::response([
            'id' => 'bfl-ack-jpy',
            'status' => 'Pending',
            'cost' => 3.0,
            'currency' => 'JPY',
        ], 200),
        'delivery.bfl.ai/*' => Http::response($tinyPng, 200, ['Content-Type' => 'image/png']),
        'example.com/*' => Http::response(['ok' => true], 200),
    ]);

    (new SubmitSynchronousImageGeneration((string) $request->getKey(), (string) $attempt2->getKey()))->handle(
        app(ProviderRegistry::class),
        app(DtoRehydrationHelper::class),
        app(ResultFinalizer::class),
        app(FallbackOrchestrator::class),
        app(StateTransitionService::class),
        app(ProviderEventRecorder::class),
    );

    $attempt2->refresh();
    expect($attempt2->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['price_evidence_rejected'] ?? null)->toBeTrue();

    app(ProviderWebhookProcessor::class)->process($attempt2, [
        'id' => 'bfl-ack-jpy',
        'status' => 'Processing',
    ]);

    $attempt2->refresh();
    expect($attempt2->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['price_evidence_rejected'] ?? null)->toBeTrue();

    if ($terminalOutcome === 'failed') {
        app(ProviderWebhookProcessor::class)->process($attempt2, [
            'id' => 'bfl-ack-jpy',
            'status' => 'Error',
        ]);

        $attempt2->refresh();
        expect($attempt2->status)->toBe(GenerationStatus::Failed)
            ->and($attempt2->price_amount_micros)->toBeNull()
            ->and($attempt2->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['price_evidence_rejected'] ?? null)->toBeTrue()
            ->and(FallbackBillingPolicy::isAttemptConfirmedFailure($attempt2))->toBeFalse();
    } else {
        app(ProviderWebhookProcessor::class)->process($attempt2, [
            'id' => 'bfl-ack-jpy',
            'status' => 'Ready',
            'result' => ['sample' => 'https://delivery.bfl.ai/sample.png'],
        ]);

        $attempt2->refresh();
        expect($attempt2->status)->toBe(GenerationStatus::Succeeded)
            ->and($attempt2->price_amount_micros)->toBeNull()
            ->and($attempt2->price_currency)->toBeNull()
            ->and($attempt2->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['price_evidence_rejected'] ?? null)->toBeTrue();
    }

    $freshRequest = $request->fresh();
    $freshReservation = BillingReservation::query()->whereKey($reservation->id)->firstOrFail();
    $wallet = $ledger->walletSnapshot((string) $company->getKey());

    expect($freshRequest->billing_contribution_provenance)->toBe('unknown')
        ->and(app(FallbackBillingPolicy::class)->resolveCustomerCharge($freshRequest))->toBeNull()
        ->and($freshReservation->status)->toBe(BillingReservation::STATUS_UNKNOWN)
        ->and((string) $wallet->balance)->toBe('1.000000000000')
        ->and((string) $wallet->reserved)->toBe('0.200000000000');
})->with([
    'costless_failed' => ['failed'],
    'costless_succeeded' => ['succeeded'],
]);

it('blocks USD catalog fallback on BFL Ready with rejected price and allows explicit terminal USD cost to resolve prior ACK rejection', function (string $scenario): void {
    config()->set('billing.enabled', true);
    config()->set('app.url', 'https://example.com');
    config()->set('services.black_forest_labs.api_key', 'test-bfl-key');
    config()->set('services.black_forest_labs.webhook_secret', 'test-bfl-secret');
    config()->set('services.black_forest_labs.base_url', 'https://api.bfl.ai/v1');

    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request, $reservation] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $request->update([
        'provider' => 'black-forest-labs',
        'model' => 'flux/flux-2-max',
        'provider_driver' => BlackForestLabsProviderDriver::class,
        'model_driver' => Flux2Max::class,
        'status' => GenerationStatus::Accepted,
        'allowed_providers' => ['replicate', 'black-forest-labs'],
    ]);

    $attempt1 = createAttempt($request, 1, GenerationStatus::Failed, null, null, true, 'provider_webhook', 'replicate');
    $attempt1->update(['superseded_at' => now('UTC')]);

    $attempt2 = ImageGenerationAttemptRecord::query()->create([
        'request_id' => (string) $request->getKey(),
        'attempt_number' => 2,
        'provider' => 'black-forest-labs',
        'model' => 'black-forest-labs/flux/flux-2-max',
        'canonical_model' => 'flux/flux-2-max',
        'provider_driver' => BlackForestLabsProviderDriver::class,
        'model_driver' => Flux2Max::class,
        'callback_token' => $request->callback_token,
        'status' => GenerationStatus::Submitted,
        'submitted_at' => now('UTC'),
        'request_payload' => ['model' => 'flux/flux-2-max', 'prompt' => 'A private prompt', 'webhook_url' => 'https://example.com/webhook'],
        'effective_payload' => ['prompt' => 'A private prompt'],
    ]);
    $request->update(['current_attempt_id' => (string) $attempt2->getKey()]);

    Storage::fake('s3');
    config()->set('filesystems.disks.s3.driver', 'local');
    Closure::bind(function (): void {
        $this->stubCallbacks = collect();
    }, Http::getFacadeRoot(), HttpClientFactory::class)();
    $tinyPng = base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', true);
    Http::fake([
        'delivery.bfl.ai/*' => Http::response($tinyPng, 200, ['Content-Type' => 'image/png']),
        'example.com/*' => Http::response(['ok' => true], 200),
    ]);

    if ($scenario === 'ready_jpy' || $scenario === 'ready_malformed') {
        $payload = [
            'id' => 'bfl-ready-rejected',
            'status' => 'Ready',
            'result' => ['sample' => 'https://delivery.bfl.ai/sample.png'],
            'cost' => $scenario === 'ready_jpy' ? 3.0 : 'bad-cost',
        ];
        if ($scenario === 'ready_jpy') {
            $payload['currency'] = 'JPY';
        }

        app(ProviderWebhookProcessor::class)->process($attempt2, $payload);

        $attempt2->refresh();
        $freshReservation = BillingReservation::query()->whereKey($reservation->id)->firstOrFail();

        expect($attempt2->status)->toBe(GenerationStatus::Succeeded)
            ->and($attempt2->price_amount_micros)->toBeNull()
            ->and($attempt2->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['price_evidence_rejected'] ?? null)->toBeTrue()
            ->and($freshReservation->status)->toBe(BillingReservation::STATUS_UNKNOWN)
            ->and(app(FallbackBillingPolicy::class)->resolveCustomerCharge($request->fresh()))->toBeNull();

        return;
    }

    $attempt2->update([
        'price_breakdown' => [
            FallbackBillingPolicy::POLICY_KEY => [
                'price_evidence_rejected' => true,
                'price_observation' => [
                    'stage' => 'submit_ack',
                    'settled' => false,
                    'rejected' => true,
                    'rejection_reason' => 'unsupported_currency',
                    'reported_cost' => '3',
                    'reported_currency' => 'JPY',
                    'amount_micros' => null,
                ],
            ],
        ],
    ]);

    app(ProviderWebhookProcessor::class)->process($attempt2, [
        'id' => 'bfl-ready-resolved',
        'status' => 'Ready',
        'result' => ['sample' => 'https://delivery.bfl.ai/sample.png'],
        'cost' => 4.0,
    ]);

    $attempt2->refresh();
    $freshRequest = $request->fresh();
    $freshReservation = BillingReservation::query()->whereKey($reservation->id)->firstOrFail();

    expect($attempt2->status)->toBe(GenerationStatus::Succeeded)
        ->and((int) $attempt2->price_amount_micros)->toBe(40_000)
        ->and($attempt2->price_currency)->toBe('USD')
        ->and($attempt2->price_source)->toBe('provider')
        ->and($attempt2->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['price_evidence_rejected'] ?? false)->toBeFalse()
        ->and($attempt2->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['price_observation']['settled'] ?? null)->toBeTrue()
        ->and($freshReservation->status)->toBe(BillingReservation::STATUS_SETTLED)
        ->and(app(FallbackBillingPolicy::class)->resolveCustomerCharge($freshRequest)['amount'] ?? null)->toBe('0.040000000000');
})->with([
    'ready_jpy' => ['ready_jpy'],
    'ready_malformed' => ['ready_malformed'],
    'ack_jpy_resolved_by_terminal_valid_cost' => ['ack_jpy_resolved_by_terminal_valid_cost'],
]);

it('retains price_observation and price_evidence_rejected on non-terminal poll/webhook and Ready-without-images downgrade', function (): void {
    config()->set('billing.enabled', true);
    config()->set('app.url', 'https://example.com');
    config()->set('services.black_forest_labs.api_key', 'test-bfl-key');
    config()->set('services.black_forest_labs.webhook_secret', 'test-bfl-secret');
    config()->set('services.black_forest_labs.base_url', 'https://api.bfl.ai/v1');

    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $request->update([
        'provider' => 'black-forest-labs',
        'model' => 'flux/flux-2-max',
        'provider_driver' => BlackForestLabsProviderDriver::class,
        'model_driver' => Flux2Max::class,
        'status' => GenerationStatus::Accepted,
        'allowed_providers' => ['black-forest-labs', 'replicate'],
    ]);

    $attempt1 = ImageGenerationAttemptRecord::query()->create([
        'request_id' => (string) $request->getKey(),
        'attempt_number' => 1,
        'provider' => 'black-forest-labs',
        'model' => 'black-forest-labs/flux/flux-2-max',
        'canonical_model' => 'flux/flux-2-max',
        'provider_driver' => BlackForestLabsProviderDriver::class,
        'model_driver' => Flux2Max::class,
        'callback_token' => $request->callback_token,
        'status' => GenerationStatus::Accepted,
        'request_payload' => ['model' => 'flux/flux-2-max', 'prompt' => 'A private prompt', 'webhook_url' => 'https://example.com/webhook'],
        'effective_payload' => ['prompt' => 'A private prompt'],
    ]);
    $request->update(['current_attempt_id' => (string) $attempt1->getKey()]);

    Queue::fake();
    Closure::bind(function (): void {
        $this->stubCallbacks = collect();
    }, Http::getFacadeRoot(), HttpClientFactory::class)();
    Http::fake([
        'api.bfl.ai/*' => Http::response([
            'id' => 'bfl-ready-empty',
            'status' => 'Ready',
            'cost' => 3.0,
            'currency' => 'JPY',
            'result' => [],
        ], 200),
    ]);

    (new SubmitSynchronousImageGeneration((string) $request->getKey(), (string) $attempt1->getKey()))->handle(
        app(ProviderRegistry::class),
        app(DtoRehydrationHelper::class),
        app(ResultFinalizer::class),
        app(FallbackOrchestrator::class),
        app(StateTransitionService::class),
        app(ProviderEventRecorder::class),
    );

    $attempt1->refresh();
    expect($attempt1->status)->toBe(GenerationStatus::Processing)
        ->and($attempt1->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['price_evidence_rejected'] ?? null)->toBeTrue();

    app(ProviderWebhookProcessor::class)->process($attempt1, [
        'id' => 'bfl-ready-empty',
        'status' => 'Processing',
        'cost' => 4.0,
        'currency' => 'EUR',
    ]);

    $attempt1->refresh();
    expect($attempt1->status)->toBe(GenerationStatus::Processing)
        ->and($attempt1->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['price_evidence_rejected'] ?? null)->toBeTrue()
        ->and($attempt1->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['price_observation'] ?? null)->toBe([
            'stage' => 'lifecycle_non_terminal',
            'settled' => false,
            'rejected' => true,
            'rejection_reason' => 'unsupported_currency',
            'amount_micros' => null,
        ]);
});

it('recomputes fresh price rejection under publishAttempt lock when StateTransitionService commits JPY rejection during artifact I/O', function (): void {
    config()->set('billing.enabled', true);
    config()->set('app.url', 'https://example.com');
    config()->set('services.black_forest_labs.api_key', 'test-bfl-key');
    config()->set('services.black_forest_labs.webhook_secret', 'test-bfl-secret');
    config()->set('services.black_forest_labs.base_url', 'https://api.bfl.ai/v1');

    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '10.00'));

    [$request, $reservation] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $request->update([
        'provider' => 'black-forest-labs',
        'model' => 'flux/flux-2-max',
        'provider_driver' => BlackForestLabsProviderDriver::class,
        'model_driver' => Flux2Max::class,
        'status' => GenerationStatus::Processing,
        'allowed_providers' => ['black-forest-labs', 'replicate'],
    ]);

    $attempt = ImageGenerationAttemptRecord::query()->create([
        'request_id' => (string) $request->getKey(),
        'attempt_number' => 1,
        'provider' => 'black-forest-labs',
        'model' => 'black-forest-labs/flux/flux-2-max',
        'canonical_model' => 'flux/flux-2-max',
        'provider_driver' => BlackForestLabsProviderDriver::class,
        'model_driver' => Flux2Max::class,
        'callback_token' => $request->callback_token,
        'status' => GenerationStatus::Processing,
        'request_payload' => ['model' => 'flux/flux-2-max', 'prompt' => 'A private prompt', 'format' => 'png'],
        'effective_payload' => ['prompt' => 'A private prompt'],
        'submitted_at' => now(),
    ]);
    $request->update(['current_attempt_id' => (string) $attempt->getKey()]);

    Storage::fake('local');
    Queue::fake();
    $pngBytes = base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO7+8k0AAAAASUVORK5CYII=', true);
    $interleaved = false;

    Closure::bind(function (): void {
        $this->stubCallbacks = collect();
    }, Http::getFacadeRoot(), HttpClientFactory::class)();
    Http::fake([
        'delivery.bfl.ai/*' => function () use ($attempt, &$interleaved, $pngBytes) {
            if (! $interleaved) {
                $interleaved = true;
                app(StateTransitionService::class)->applyAttemptLifecycleUpdate(
                    $attempt,
                    new LifecycleUpdateData(
                        status: GenerationStatus::Processing,
                        meta: ['bfl_status' => 'Processing', 'attempt' => 1],
                        priceEvidenceRejected: true,
                        priceObservation: [
                            'stage' => 'lifecycle_non_terminal',
                            'settled' => false,
                            'rejected' => true,
                            'rejection_reason' => 'unsupported_currency',
                            'reported_cost' => '3.0',
                            'reported_currency' => 'JPY',
                            'amount_micros' => null,
                        ],
                    ),
                    'webhook',
                );
            }

            return Http::response($pngBytes, 200, ['Content-Type' => 'image/png']);
        },
    ]);

    $preClaimUpdate = new LifecycleUpdateData(
        status: GenerationStatus::Succeeded,
        response: new ImageGenerationResponseData(
            model: 'flux/flux-2-max',
            provider: 'black-forest-labs',
            prompt: 'A private prompt',
            images: [
                new GeneratedImageData(
                    providerAssetId: null,
                    mimeType: 'image/png',
                    binaryPayload: null,
                    sourceUrl: 'https://delivery.bfl.ai/interleave-sample.png',
                    format: 'png',
                ),
            ],
            format: 'png',
        ),
        price: new PriceData(
            amountMicros: 50_000,
            currency: 'USD',
            source: 'calculated',
            breakdown: ['bfl_input_mp' => 1.0, 'bfl_output_mp' => 1.0],
        ),
    );

    $finalizer = app(ResultFinalizer::class);
    $finalizedAttempt = $finalizer->finalizeAttempt($attempt, $preClaimUpdate);
    $finalizedRequest = $finalizer->finalizeRequestFromAttempt($request->fresh(), $finalizedAttempt);

    expect($interleaved)->toBeTrue()
        ->and($finalizedAttempt->status)->toBe(GenerationStatus::Succeeded)
        ->and($finalizedAttempt->price_amount_micros)->toBeNull()
        ->and($finalizedAttempt->price_currency)->toBeNull()
        ->and($finalizedAttempt->price_source)->toBeNull()
        ->and($finalizedAttempt->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['price_evidence_rejected'] ?? null)->toBeTrue()
        ->and($finalizedAttempt->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['price_observation'] ?? null)->toBe([
            'stage' => 'lifecycle_non_terminal',
            'settled' => false,
            'rejected' => true,
            'rejection_reason' => 'unsupported_currency',
            'amount_micros' => null,
        ])
        ->and($finalizedAttempt->result_files)->toHaveCount(1)
        ->and(MediaStorageObject::query()->where('request_id', (string) $request->getKey())->count())->toBe(1)
        ->and($finalizedRequest->price_amount_micros)->toBeNull()
        ->and($finalizedRequest->cost_usd)->toBeNull();

    $resourcePayload = (new ImageGenerationStatusResource($finalizedRequest->fresh()))->toArray(Request::create('/'));
    expect($resourcePayload['billing']['provenance'] ?? null)->toBe('unknown')
        ->and($resourcePayload['billing'])->not->toHaveKey('customer_charge');

    $freshReservation = BillingReservation::query()->whereKey($reservation->id)->firstOrFail();
    $wallet = $ledger->walletSnapshot((string) $company->getKey());
    expect($freshReservation->status)->toBe('unknown')
        ->and((string) $wallet->balance)->toBe('10.000000000000')
        ->and((string) $wallet->reserved)->toBe('0.200000000000');
});

it('allows an explicit valid settled provider price to win over a concurrent JPY rejection during artifact I/O without duplicating artifacts', function (): void {
    config()->set('billing.enabled', true);
    config()->set('app.url', 'https://example.com');
    config()->set('services.black_forest_labs.api_key', 'test-bfl-key');
    config()->set('services.black_forest_labs.webhook_secret', 'test-bfl-secret');
    config()->set('services.black_forest_labs.base_url', 'https://api.bfl.ai/v1');

    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '10.00'));

    [$request] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $request->update([
        'provider' => 'black-forest-labs',
        'model' => 'flux/flux-2-max',
        'provider_driver' => BlackForestLabsProviderDriver::class,
        'model_driver' => Flux2Max::class,
        'status' => GenerationStatus::Processing,
        'allowed_providers' => ['black-forest-labs', 'replicate'],
    ]);

    $attempt = ImageGenerationAttemptRecord::query()->create([
        'request_id' => (string) $request->getKey(),
        'attempt_number' => 1,
        'provider' => 'black-forest-labs',
        'model' => 'black-forest-labs/flux/flux-2-max',
        'canonical_model' => 'flux/flux-2-max',
        'provider_driver' => BlackForestLabsProviderDriver::class,
        'model_driver' => Flux2Max::class,
        'callback_token' => $request->callback_token,
        'status' => GenerationStatus::Processing,
        'request_payload' => ['model' => 'flux/flux-2-max', 'prompt' => 'A private prompt', 'format' => 'png'],
        'effective_payload' => ['prompt' => 'A private prompt'],
        'submitted_at' => now(),
    ]);
    $request->update(['current_attempt_id' => (string) $attempt->getKey()]);

    Storage::fake('local');
    Queue::fake();
    $pngBytes = base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO7+8k0AAAAASUVORK5CYII=', true);
    $interleaved = false;

    Closure::bind(function (): void {
        $this->stubCallbacks = collect();
    }, Http::getFacadeRoot(), HttpClientFactory::class)();
    Http::fake([
        'delivery.bfl.ai/*' => function () use ($attempt, &$interleaved, $pngBytes) {
            if (! $interleaved) {
                $interleaved = true;
                app(StateTransitionService::class)->applyAttemptLifecycleUpdate(
                    $attempt,
                    new LifecycleUpdateData(
                        status: GenerationStatus::Processing,
                        meta: ['bfl_status' => 'Processing'],
                        priceEvidenceRejected: true,
                        priceObservation: [
                            'stage' => 'lifecycle_non_terminal',
                            'settled' => false,
                            'rejected' => true,
                            'rejection_reason' => 'unsupported_currency',
                            'reported_cost' => '3.0',
                            'reported_currency' => 'JPY',
                            'amount_micros' => null,
                        ],
                    ),
                    'webhook',
                );
            }

            return Http::response($pngBytes, 200, ['Content-Type' => 'image/png']);
        },
    ]);

    $settledUpdate = new LifecycleUpdateData(
        status: GenerationStatus::Succeeded,
        response: new ImageGenerationResponseData(
            model: 'flux/flux-2-max',
            provider: 'black-forest-labs',
            prompt: 'A private prompt',
            images: [
                new GeneratedImageData(
                    providerAssetId: null,
                    mimeType: 'image/png',
                    binaryPayload: null,
                    sourceUrl: 'https://delivery.bfl.ai/interleave-settled.png',
                    format: 'png',
                ),
            ],
            format: 'png',
        ),
        price: new PriceData(
            amountMicros: 45_000,
            currency: 'USD',
            source: 'provider',
            breakdown: ['bfl_cost_credits' => 4.5],
        ),
        priceEvidenceRejected: false,
        priceObservation: [
            'stage' => 'terminal_succeeded',
            'settled' => true,
            'rejected' => false,
            'rejection_reason' => null,
            'reported_cost' => '4.5',
            'reported_currency' => 'USD',
            'amount_micros' => 45_000,
        ],
    );

    $finalizer = app(ResultFinalizer::class);
    $finalizedAttempt = $finalizer->finalizeAttempt($attempt, $settledUpdate);
    $finalizedRequest = $finalizer->finalizeRequestFromAttempt($request->fresh(), $finalizedAttempt);

    expect($interleaved)->toBeTrue()
        ->and((int) $finalizedAttempt->price_amount_micros)->toBe(45_000)
        ->and($finalizedAttempt->price_currency)->toBe('USD')
        ->and($finalizedAttempt->price_source)->toBe('provider')
        ->and($finalizedAttempt->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['price_evidence_rejected'] ?? null)->toBeNull()
        ->and($finalizedAttempt->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['price_observation'] ?? null)->toBe([
            'stage' => 'terminal_succeeded',
            'settled' => true,
            'rejected' => false,
            'rejection_reason' => null,
            'amount_micros' => 45_000,
        ])
        ->and($finalizedAttempt->result_files)->toHaveCount(1)
        ->and(MediaStorageObject::query()->where('request_id', (string) $request->getKey())->count())->toBe(1)
        ->and((int) $finalizedRequest->price_amount_micros)->toBe(45_000);
});

it('rewrites legacy price observations using only typed billing evidence', function (): void {
    $legacy = [
        'stage' => 'submit_ack',
        'settled' => false,
        'rejected' => true,
        'rejection_reason' => 'unsupported_currency',
        'reported_cost' => '3',
        'reported_currency' => 'JPY',
        'amount_micros' => null,
    ];
    $breakdown = [FallbackBillingPolicy::POLICY_KEY => [
        ...FallbackBillingPolicy::attemptFailureMarker('provider_poll'),
        'price_observation' => $legacy,
    ]];
    $attempt = new ImageGenerationAttemptRecord;
    $attempt->status = GenerationStatus::Failed;
    $attempt->price_breakdown = $breakdown;
    expect(FallbackBillingPolicy::isAttemptConfirmedFailure($attempt))->toBeFalse();

    $rewritten = FallbackBillingPolicy::mergeAttemptMarker($breakdown);
    expect($rewritten[FallbackBillingPolicy::POLICY_KEY]['price_observation'])->toBe([
        'stage' => 'submit_ack',
        'settled' => false,
        'rejected' => true,
        'rejection_reason' => 'unsupported_currency',
        'amount_micros' => null,
    ]);
    $attempt->price_breakdown = $rewritten;
    expect(FallbackBillingPolicy::isAttemptConfirmedFailure($attempt))->toBeFalse();

    $rejected = FallbackBillingPolicy::mergeAttemptMarker($rewritten, $legacy, priceEvidenceRejected: true);
    $quote = FallbackBillingPolicy::mergeAttemptMarker($rejected, [
        'stage' => 'lifecycle_non_terminal',
        'settled' => false,
        'rejected' => false,
        'rejection_reason' => null,
        'amount_micros' => 30_000,
    ]);
    expect($quote[FallbackBillingPolicy::POLICY_KEY]['price_evidence_rejected'])->toBeTrue();

    $settled = FallbackBillingPolicy::mergeAttemptMarker($quote, [
        'stage' => 'terminal_failed',
        'settled' => true,
        'rejected' => false,
        'rejection_reason' => null,
        'amount_micros' => 0,
    ], clearRejectedOnSettledPrice: true);
    expect($settled[FallbackBillingPolicy::POLICY_KEY])->not->toHaveKey('price_evidence_rejected')
        ->and($settled[FallbackBillingPolicy::POLICY_KEY]['price_observation']['amount_micros'])->toBe(0)
        ->and($settled[FallbackBillingPolicy::POLICY_KEY]['price_observation']['settled'])->toBeTrue();
});

it('omits unrecognized categories and does not coerce untyped price metadata', function (): void {
    $breakdown = FallbackBillingPolicy::mergeAttemptMarker(null, [
        'stage' => 'pending',
        'settled' => 'true',
        'rejected' => 'false',
        'rejection_reason' => 'unknown',
        'amount_micros' => '0',
        'currency' => 'USD',
    ]);

    expect($breakdown[FallbackBillingPolicy::POLICY_KEY]['price_observation'])->toBe([
        'stage' => null,
        'settled' => false,
        'rejected' => false,
        'rejection_reason' => null,
        'amount_micros' => null,
    ]);
});

it('preserves existing price_observation on failed finalization without a new price', function (): void {
    config()->set('billing.enabled', true);
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '10.00'));

    [$request] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $attempt = ImageGenerationAttemptRecord::query()->create([
        'request_id' => (string) $request->getKey(),
        'attempt_number' => 1,
        'provider' => 'black-forest-labs',
        'model' => 'black-forest-labs/flux/flux-2-max',
        'canonical_model' => 'flux/flux-2-max',
        'provider_driver' => BlackForestLabsProviderDriver::class,
        'model_driver' => Flux2Max::class,
        'callback_token' => $request->callback_token,
        'status' => GenerationStatus::Processing,
        'request_payload' => ['model' => 'flux/flux-2-max', 'prompt' => 'A private prompt'],
        'effective_payload' => ['prompt' => 'A private prompt'],
        'submitted_at' => now(),
    ]);
    $request->update(['current_attempt_id' => (string) $attempt->getKey()]);

    $staleAttemptRef = $attempt->fresh();

    app(StateTransitionService::class)->applyAttemptLifecycleUpdate(
        $attempt,
        new LifecycleUpdateData(
            status: GenerationStatus::Processing,
            meta: ['bfl_status' => 'Processing', 'retry_count' => 2],
            priceEvidenceRejected: false,
            priceObservation: [
                'stage' => 'lifecycle_non_terminal',
                'settled' => false,
                'rejected' => false,
                'rejection_reason' => null,
                'reported_cost' => '2.5',
                'reported_currency' => 'USD',
                'amount_micros' => 25_000,
            ],
        ),
        'poll',
    );

    $failedUpdate = new LifecycleUpdateData(
        status: GenerationStatus::Failed,
        failure: new NormalizedFailureData(
            code: 'bfl_error',
            message: 'Image generation failed',
            meta: ['bfl_status' => 'Error', 'retryable' => false, 'http_status' => 500],
        ),
        price: null,
        providerConfirmedFailure: true,
        failureCertaintyOrigin: 'provider_confirmed_failure',
        priceEvidenceRejected: false,
        priceObservation: null,
    );

    $finalizedAttempt = app(ResultFinalizer::class)->finalizeAttempt($staleAttemptRef, $failedUpdate);

    expect($finalizedAttempt->status)->toBe(GenerationStatus::Failed)
        ->and($finalizedAttempt->price_amount_micros)->toBeNull()
        ->and($finalizedAttempt->error_payload['meta'])->toBe([
            'bfl_status' => 'Error',
            'retryable' => false,
            'http_status' => 500,
        ])
        ->and($finalizedAttempt->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['provider_confirmed_failure'] ?? null)->toBeTrue()
        ->and($finalizedAttempt->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['price_observation'] ?? null)->toBe([
            'stage' => 'lifecycle_non_terminal',
            'settled' => false,
            'rejected' => false,
            'rejection_reason' => null,
            'amount_micros' => 25_000,
        ]);
});

it('marks BFL 1e308 overflow cost as rejected on both failed and succeeded paths without catalog fallback or customer-free absorption', function (mixed $overflowCost, string $bflStatus): void {
    config()->set('billing.enabled', true);
    config()->set('app.url', 'https://example.com');
    config()->set('services.black_forest_labs.api_key', 'test-bfl-key');
    config()->set('services.black_forest_labs.webhook_secret', 'test-bfl-secret');
    config()->set('services.black_forest_labs.base_url', 'https://api.bfl.ai/v1');

    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '10.00'));

    [$request, $reservation] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace);
    $request->update([
        'provider' => 'black-forest-labs',
        'model' => 'flux/flux-2-max',
        'provider_driver' => BlackForestLabsProviderDriver::class,
        'model_driver' => Flux2Max::class,
        'status' => GenerationStatus::Processing,
        'allowed_providers' => ['black-forest-labs', 'replicate'],
    ]);

    $attempt1 = ImageGenerationAttemptRecord::query()->create([
        'request_id' => (string) $request->getKey(),
        'attempt_number' => 1,
        'provider' => 'black-forest-labs',
        'model' => 'black-forest-labs/flux/flux-2-max',
        'canonical_model' => 'flux/flux-2-max',
        'provider_driver' => BlackForestLabsProviderDriver::class,
        'model_driver' => Flux2Max::class,
        'callback_token' => $request->callback_token,
        'status' => GenerationStatus::Processing,
        'request_payload' => ['model' => 'flux/flux-2-max', 'prompt' => 'A private prompt', 'width' => 1024, 'height' => 1024],
        'effective_payload' => ['prompt' => 'A private prompt'],
        'submitted_at' => now(),
    ]);
    $request->update(['current_attempt_id' => (string) $attempt1->getKey()]);

    Storage::fake('local');
    Queue::fake();
    $pngBytes = base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO7+8k0AAAAASUVORK5CYII=', true);
    Closure::bind(function (): void {
        $this->stubCallbacks = collect();
    }, Http::getFacadeRoot(), HttpClientFactory::class)();
    Http::fake([
        'delivery.bfl.ai/*' => Http::response($pngBytes, 200, ['Content-Type' => 'image/png']),
    ]);

    $payload = [
        'id' => 'bfl-overflow',
        'status' => $bflStatus,
        'cost' => $overflowCost,
        'currency' => 'USD',
    ];
    if ($bflStatus === 'Ready') {
        $payload['result'] = ['sample' => 'https://delivery.bfl.ai/overflow-sample.png'];
    } else {
        $payload['error'] = 'upstream error';
    }

    app(ProviderWebhookProcessor::class)->process($attempt1, $payload);

    $attempt1->refresh();
    $request->refresh();
    $freshReservation = BillingReservation::query()->whereKey($reservation->id)->firstOrFail();

    expect($attempt1->price_amount_micros)->toBeNull()
        ->and($attempt1->price_currency)->toBeNull()
        ->and($attempt1->price_source)->toBeNull()
        ->and($attempt1->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['price_evidence_rejected'] ?? null)->toBeTrue()
        ->and($attempt1->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['price_observation']['rejected'] ?? null)->toBeTrue()
        ->and($attempt1->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['price_observation']['rejection_reason'] ?? null)->toBe('malformed_cost')
        ->and($request->price_amount_micros)->toBeNull()
        ->and($freshReservation->status)->toBe('unknown');

    $resourcePayload = (new ImageGenerationStatusResource($request))->toArray(Request::create('/'));
    expect($resourcePayload['billing']['provenance'] ?? null)->toBe('unknown')
        ->and($resourcePayload['billing'])->not->toHaveKey('customer_charge')
        ->and(array_keys($resourcePayload['billing']))->toBe([
            'observation_unit',
            'provenance',
            'amount',
            'currency',
            'currency_kind',
            'cost_category',
        ]);
})->with([
    'failed_float_1e308' => [1e308, 'Failed'],
    'failed_string_1e308' => ['1e308', 'Failed'],
    'ready_string_1e308' => ['1e308', 'Ready'],
]);

it('keeps Vertex ratings-only safety withholdings with blocked false or missing and finishReason STOP unconfirmed in a 2-attempt pinned fallback', function (array $safetyRating): void {
    config()->set('billing.enabled', true);
    config()->set('services.vertex.api_key', 'test-vertex-key');
    config()->set('services.vertex.project_id', 'test-project');
    config()->set('services.vertex.location', 'us-central1');
    config()->set('services.vertex.base_url', 'https://aiplatform.googleapis.com/v1');

    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request, $reservation] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace, '0.200000000000');
    createAttempt($request, 1, GenerationStatus::Failed, null, null, true, 'provider_submit_4xx', 'replicate', 'provider_failed');

    $attempt2 = ImageGenerationAttemptRecord::query()->create([
        'request_id' => (string) $request->getKey(),
        'attempt_number' => 2,
        'provider' => 'vertex',
        'model' => 'vertex/google/nano-banana-2',
        'canonical_model' => 'google/nano-banana-2',
        'provider_driver' => VertexProviderDriver::class,
        'model_driver' => VertexNanoBanana2::class,
        'callback_token' => $request->callback_token,
        'status' => GenerationStatus::Accepted,
        'request_payload' => ['model' => 'google/nano-banana-2', 'prompt' => 'A private prompt'],
        'effective_payload' => ['prompt' => 'A private prompt'],
    ]);
    $request->update([
        'current_attempt_id' => (string) $attempt2->getKey(),
        'provider' => 'vertex',
        'provider_driver' => VertexProviderDriver::class,
        'model_driver' => VertexNanoBanana2::class,
    ]);

    Closure::bind(function (): void {
        $this->stubCallbacks = collect();
    }, Http::getFacadeRoot(), HttpClientFactory::class)();
    Http::fake([
        '*' => Http::response([
            'candidates' => [
                [
                    'finishReason' => 'STOP',
                    'safetyRatings' => [$safetyRating],
                    'content' => [
                        'parts' => [
                            ['text' => 'Withheld locally.'],
                        ],
                    ],
                ],
            ],
        ], 200),
    ]);

    app()->call([
        new SubmitSynchronousImageGeneration((string) $request->getKey(), (string) $attempt2->getKey()),
        'handle',
    ]);

    $attempt2->refresh();
    $request->refresh();
    $freshReservation = BillingReservation::query()->whereKey($reservation->id)->firstOrFail();

    expect($attempt2->status)->toBe(GenerationStatus::Failed)
        ->and($attempt2->error_code)->toBe('vertex_safety_block')
        ->and($attempt2->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['provider_confirmed_failure'] ?? false)->toBeFalse()
        ->and($request->status)->toBe(GenerationStatus::Failed)
        ->and($freshReservation->status)->toBe('unknown')
        ->and($ledger->walletSnapshot((string) $company->getKey())->reserved)->toBe('0.200000000000');

    $resourcePayload = (new ImageGenerationStatusResource($request))->toArray(Request::create('/'));
    expect($resourcePayload['billing']['provenance'] ?? null)->toBe('unknown')
        ->and($resourcePayload['billing'])->not->toHaveKey('customer_charge');

    $aggregates = MediaBillingAggregate::query()
        ->where('project_id', (string) $project->getKey())
        ->get();
    expect($aggregates)->toHaveCount(1)
        ->and($aggregates->first()->currency)->toBe('XXX')
        ->and((float) $aggregates->first()->priced_total)->toBe(0.0);
})->with([
    'high_blocked_false_stop' => [
        ['category' => 'HARM_CATEGORY_HATE_SPEECH', 'probability' => 'HIGH', 'blocked' => false],
    ],
    'medium_missing_blocked_stop' => [
        ['category' => 'HARM_CATEGORY_SEXUALLY_EXPLICIT', 'probability' => 'MEDIUM'],
    ],
]);

it('settles Vertex explicit SAFETY or blocked true at zero EUR customer charge in a 2-attempt pinned fallback', function (array $safetyRating, string $finishReason): void {
    config()->set('billing.enabled', true);
    config()->set('services.vertex.api_key', 'test-vertex-key');
    config()->set('services.vertex.project_id', 'test-project');
    config()->set('services.vertex.location', 'us-central1');
    config()->set('services.vertex.base_url', 'https://aiplatform.googleapis.com/v1');

    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    [$request, $reservation] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace, '0.200000000000');
    createAttempt($request, 1, GenerationStatus::Failed, null, null, true, 'provider_submit_4xx', 'replicate', 'provider_failed');

    $attempt2 = ImageGenerationAttemptRecord::query()->create([
        'request_id' => (string) $request->getKey(),
        'attempt_number' => 2,
        'provider' => 'vertex',
        'model' => 'vertex/google/nano-banana-2',
        'canonical_model' => 'google/nano-banana-2',
        'provider_driver' => VertexProviderDriver::class,
        'model_driver' => VertexNanoBanana2::class,
        'callback_token' => $request->callback_token,
        'status' => GenerationStatus::Accepted,
        'request_payload' => ['model' => 'google/nano-banana-2', 'prompt' => 'A private prompt'],
        'effective_payload' => ['prompt' => 'A private prompt'],
    ]);
    $request->update([
        'current_attempt_id' => (string) $attempt2->getKey(),
        'provider' => 'vertex',
        'provider_driver' => VertexProviderDriver::class,
        'model_driver' => VertexNanoBanana2::class,
    ]);

    Closure::bind(function (): void {
        $this->stubCallbacks = collect();
    }, Http::getFacadeRoot(), HttpClientFactory::class)();
    Http::fake([
        '*' => Http::response([
            'candidates' => [
                [
                    'finishReason' => $finishReason,
                    'safetyRatings' => [$safetyRating],
                ],
            ],
        ], 200),
    ]);

    app()->call([
        new SubmitSynchronousImageGeneration((string) $request->getKey(), (string) $attempt2->getKey()),
        'handle',
    ]);

    $attempt2->refresh();
    $request->refresh();
    $freshReservation = BillingReservation::query()->whereKey($reservation->id)->firstOrFail();

    expect($attempt2->status)->toBe(GenerationStatus::Failed)
        ->and($attempt2->error_code)->toBe('vertex_safety_block')
        ->and($attempt2->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['provider_confirmed_failure'] ?? null)->toBeTrue()
        ->and($attempt2->price_breakdown[FallbackBillingPolicy::POLICY_KEY]['certainty_origin'] ?? null)->toBe('provider_submit_status')
        ->and($request->status)->toBe(GenerationStatus::Failed)
        ->and($freshReservation->status)->toBe('settled')
        ->and($freshReservation->settled_amount)->toBe('0.000000000000')
        ->and($ledger->walletSnapshot((string) $company->getKey())->reserved)->toBe('0.000000000000');

    $resourcePayload = (new ImageGenerationStatusResource($request))->toArray(Request::create('/'));
    expect($resourcePayload['billing']['customer_charge']['amount'] ?? null)->toBe('0.000000000000')
        ->and($resourcePayload['billing']['provenance'] ?? null)->toBe('unknown');
})->with([
    'finish_reason_safety' => [
        ['category' => 'HARM_CATEGORY_HATE_SPEECH', 'probability' => 'LOW', 'blocked' => false],
        'SAFETY',
    ],
    'strict_blocked_true' => [
        ['category' => 'HARM_CATEGORY_DANGEROUS_CONTENT', 'probability' => 'LOW', 'blocked' => true],
        'STOP',
    ],
]);

it('guards Request.cost_usd DECIMAL(16,8) range on terminal PostgreSQL writes while preserving full micros, native billing, aggregates, and delivery', function (
    array $attemptMicros,
    string $attemptCurrency,
    ?string $expectedCostUsd,
    ?float $expectedWireCostUsd,
    string $expectedChargeAmount,
    string $expectedAggregateAmount,
): void {
    config()->set('billing.enabled', true);

    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);

    BillingWallet::query()->updateOrCreate(
        ['company_id' => (string) $company->getKey()],
        [
            'currency' => 'EUR',
            'balance_amount' => '10000000000000.000000000000',
            'reserved_amount' => '0.000000000000',
        ],
    );

    [$request, $reservation] = createPinnedMediaGeneration($company, $project, $apiKey, $workspace, '0.200000000000');
    $request->update(['submitted_at' => now('UTC')]);

    $lastAttempt = null;
    foreach ($attemptMicros as $index => $micros) {
        $isLast = $index === count($attemptMicros) - 1;
        $lastAttempt = createAttempt(
            $request,
            $index + 1,
            $isLast ? GenerationStatus::Succeeded : GenerationStatus::Failed,
            $micros,
            $attemptCurrency,
            true,
            $isLast ? null : 'provider_submit_4xx',
            'black-forest-labs',
            $isLast ? null : 'provider_failed',
        );
    }

    $finalized = app(ResultFinalizer::class)->finalizeRequestFromAttempt($request->fresh(), $lastAttempt->fresh());

    $freshReservation = BillingReservation::query()->whereKey($reservation->id)->firstOrFail();
    $deliveryEvent = ImageGenerationDeliveryEvent::query()
        ->where('request_id', (string) $finalized->getKey())
        ->where('event_name', 'image_generation_finalized')
        ->first();

    expect($finalized->status)->toBe(GenerationStatus::Succeeded)
        ->and($finalized->price_amount_micros)->toBe(end($attemptMicros))
        ->and($finalized->price_currency)->toBe($attemptCurrency)
        ->and($finalized->cost_usd)->toBe($expectedCostUsd)
        ->and($freshReservation->status)->toBe('settled')
        ->and($freshReservation->settled_amount)->toBe($expectedChargeAmount)
        ->and($deliveryEvent)->not->toBeNull();

    $aggregate = MediaBillingAggregate::query()
        ->where('project_id', (string) $project->getKey())
        ->where('currency', $attemptCurrency)
        ->firstOrFail();
    expect($aggregate->priced_total)->toBe($expectedAggregateAmount);

    $resourcePayload = (new ImageGenerationStatusResource($finalized))->toArray(Request::create('/'));
    if ($expectedWireCostUsd === null) {
        expect(array_key_exists('cost_usd', $resourcePayload))->toBeFalse();
    } else {
        expect($resourcePayload['cost_usd'] ?? null)->toBe($expectedWireCostUsd);
    }
    expect($resourcePayload['billing']['provenance'] ?? null)->toBe('priced')
        ->and($resourcePayload['billing']['amount'] ?? null)->toBe($expectedChargeAmount)
        ->and($resourcePayload['billing']['currency'] ?? null)->toBe($attemptCurrency);
})->with([
    'usd_exact_100000000_boundary_omits_mirror' => [
        [100_000_000_000_000],
        'USD',
        null,
        null,
        '100000000.000000000000',
        '100000000.000000000000',
    ],
    'usd_max_below_bound_writes_mirror' => [
        [99_999_999_999_999],
        'USD',
        '99999999.99999900',
        99999999.999999,
        '99999999.999999000000',
        '99999999.999999000000',
    ],
    'usd_multi_attempt_sum_crosses_boundary_omits_mirror' => [
        [60_000_000_000_000, 50_000_000_000_000],
        'USD',
        null,
        null,
        '110000000.000000000000',
        '110000000.000000000000',
    ],
    'usd_php_int_max_micros_omits_mirror_and_settles' => [
        [PHP_INT_MAX],
        'USD',
        null,
        null,
        '9223372036854.775807000000',
        '9223372036854.775807000000',
    ],
    'usd_zero_writes_actual_zero_mirror' => [
        [0],
        'USD',
        '0.00000000',
        0.0,
        '0.000000000000',
        '0.000000000000',
    ],
    'eur_never_mirrors_cost_usd' => [
        [25_000],
        'EUR',
        null,
        null,
        '0.025000000000',
        '0.025000000000',
    ],
]);
