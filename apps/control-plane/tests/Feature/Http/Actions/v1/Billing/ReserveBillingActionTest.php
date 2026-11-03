<?php

declare(strict_types=1);

use App\Models\BillingNotice;
use App\Models\BillingReservation;
use App\Models\BillingWallet;
use App\Models\Project;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\BillingWalletService;
use App\Services\Billing\Internal\BillingInternalSignature;
use Illuminate\Support\Facades\DB;
use Tests\Support\BillingFixtures;
use Tests\Support\BillingInternalFixtures;
use Tests\Support\BillingInternalRequests;

uses(BillingFixtures::class, BillingInternalFixtures::class, BillingInternalRequests::class);

$billingOperationContract = json_decode(
    file_get_contents(dirname(__DIR__, 8).'/packages/contracts/fixtures/billing-operation-cases.json') ?: 'null',
    true,
    flags: JSON_THROW_ON_ERROR,
);
$billingOperationCases = [];
foreach ($billingOperationContract['cases'] as $case) {
    $billingOperationCases[$case['name']] = [$case];
}

beforeEach(function (): void {
    config()->set('billing.enabled', true);
});

it('quotes from persisted model pricing and reserves before paid work', function (): void {
    $fixture = $this->billingInternalTurn();
    $path = '/internal/v1/billing/reservations';

    $response = $this->signedBillingPost($path, $fixture['payload']);

    $response
        ->assertSuccessful()
        ->assertJsonPath('data.currency', 'EUR')
        ->assertJsonPath('data.max_amount', '0.002200000000')
        ->assertJsonPath('data.max_tokens', 100)
        ->assertJsonPath('data.max_price.prompt', '1.000000000000')
        ->assertJsonPath('data.max_price.completion', '2.000000000000')
        ->assertJsonPath('data.max_price.request', '0.001000000000')
        ->assertJsonMissingPath('data.max_price.total')
        ->assertJsonPath('data.status', 'held');

    $document = json_decode((string) $response->getContent(), flags: JSON_THROW_ON_ERROR);

    expect(property_exists($document->data, 'tool_limits'))->toBeFalse();

    expect(BillingReservation::query()->count())->toBe(1)
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('reserved_amount'))
        ->toBe('0.002200000000');
});

it('accepts the persisted LLM purpose operation and rejects mismatched source claims', function (): void {
    $fixture = $this->billingInternalTurn();
    $path = '/internal/v1/billing/reservations';
    $payload = [...$fixture['payload'], 'operation' => $fixture['payload']['purpose']];

    $this->signedBillingPost($path, $payload)
        ->assertSuccessful()
        ->assertJsonPath('data.status', 'held');

    $this->signedBillingPost($path, [...$payload, 'operation' => 'chat'])
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_source_mismatch');

    $this->signedBillingPost($path, [...$payload, 'purpose' => 'title'])
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_source_mismatch');

    $this->signedBillingPost($path, [...$payload, 'owner_token' => 'owner_wrong'])
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_source_mismatch');

    $this->signedBillingPost($path, [...$payload, 'claim_token' => 'claim_wrong'])
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_source_unbound');

    expect(BillingReservation::query()->count())->toBe(1);
});

it('binds shared billing operation cases and settles a nonempty held reservation', function (array $case): void {
    $fixture = $case['origin_type'] === 'wiki_operation'
        ? $this->billingInternalWikiAttempt()
        : $this->billingInternalTurn();

    if ($case['origin_type'] === 'turn') {
        $fixture['invocation']->forceFill([
            'purpose' => $case['purpose'],
            'phase' => $case['phase'],
        ])->save();
    }

    $payload = [
        ...$fixture['payload'],
        'purpose' => $case['purpose'],
        'operation' => $case['operation'],
    ];
    $path = '/internal/v1/billing/reservations';
    $reservation = $this->signedBillingPost($path, $payload);

    $reservation
        ->assertSuccessful()
        ->assertJsonPath('data.status', 'held');

    $reservationId = $reservation->json('data.reservation_id');
    expect($reservationId)->toBeString()->not->toBeEmpty();

    foreach (['chat', 'chat_stream'] as $transportOperation) {
        $this->signedBillingPost($path, [...$payload, 'operation' => $transportOperation])
            ->assertStatus(409)
            ->assertJsonPath('error.code', 'billing_source_mismatch');
    }

    if ($case['phase'] !== null) {
        $this->signedBillingPost($path, [...$payload, 'operation' => $case['purpose']])
            ->assertStatus(409)
            ->assertJsonPath('error.code', 'billing_source_mismatch');
    }

    $wrongPurpose = $case['purpose'] === 'title' ? 'orchestrator' : 'title';
    $this->signedBillingPost($path, [...$payload, 'purpose' => $wrongPurpose])
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_source_mismatch');

    $otherProject = Project::factory()->create(['company_id' => $fixture['company']->getKey()]);
    $this->signedBillingPost($path, [...$payload, 'project_id' => $otherProject->getKey()])
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_source_mismatch');

    $this->signedBillingPost($path, [...$payload, 'owner_token' => 'owner_wrong'])
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_source_mismatch');

    $this->signedBillingPost($path, [...$payload, 'claim_token' => 'claim_wrong'])
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_source_unbound');

    $observation = $this->billingObservation(
        $fixture['invocation'],
        '0.001000000000',
        'USD',
        'provider_reported',
        'operation-case-'.$case['name'],
    );
    $this->signedBillingPost(
        '/internal/v1/billing/reservations/'.$reservationId.'/settle',
        [...$payload, 'observation_id' => (string) $observation->getKey()],
    )
        ->assertSuccessful()
        ->assertJsonPath('data.reservation_id', $reservationId)
        ->assertJsonPath('data.status', 'settled');

    expect(BillingReservation::query()->count())->toBe(1)
        ->and(BillingReservation::query()->whereKey($reservationId)->value('settled_amount'))
        ->toBe('0.001000000000')
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('reserved_amount'))
        ->toBe('0.000000000000');
})->with($billingOperationCases);

it('returns the original held reservation for an idempotent invocation retry', function (): void {
    $fixture = $this->billingInternalTurn();
    $path = '/internal/v1/billing/reservations';
    $first = $this->signedBillingPost($path, $fixture['payload'])->assertSuccessful();
    $second = $this->signedBillingPost($path, $fixture['payload'])->assertSuccessful();

    expect($second->json('data.reservation_id'))->toBe($first->json('data.reservation_id'))
        ->and(BillingReservation::query()->count())->toBe(1)
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('reserved_amount'))
        ->toBe('0.002200000000');
});

it('rejects a body that declares prompt or cost data', function (): void {
    $fixture = $this->billingInternalTurn();
    $payload = [...$fixture['payload'], 'prompt' => 'private input', 'max_amount' => '0.000001'];

    $this->signedBillingPost('/internal/v1/billing/reservations', $payload)
        ->assertUnprocessable()
        ->assertJsonPath('error.type', 'validation_error');

    expect(BillingReservation::query()->count())->toBe(0);
});

it('distinguishes positive but insufficient credit from an exhausted wallet', function (): void {
    $fixture = $this->billingInternalTurn();
    DB::table('billing_wallets')->where('company_id', $fixture['company']->getKey())
        ->update(['balance_amount' => '0.001000000000']);

    $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertStatus(402)
        ->assertJsonPath('error.details.notice.type', 'billing.credit_exhausted')
        ->assertJsonPath('error.details.notice.reason', 'credit_insufficient')
        ->assertJsonMissingPath('error.details.notice.amount')
        ->assertJsonMissingPath('error.details.notice.remaining');

    expect(BillingReservation::query()->count())->toBe(0);
});

it('returns scoped project and key cap details without reporting company credit', function (): void {
    $fixture = $this->billingInternalTurn();
    $admin = $this->billingAdmin($fixture['company']);
    $ledger = app(BillingLedger::class);
    $ledger->setLimit((string) $fixture['project']->getKey(), null, '0.001', null, $admin);
    $path = '/internal/v1/billing/reservations';

    $this->signedBillingPost($path, $fixture['payload'])
        ->assertStatus(402)
        ->assertJsonPath('error.code', 'billing_project_limit_reached')
        ->assertJsonPath('error.details.notice.scope', 'project')
        ->assertJsonPath('error.details.notice.reason', 'limit_insufficient')
        ->assertJsonPath('error.details.notice.amount', '0.001000000000')
        ->assertJsonPath('error.details.notice.remaining', '0.001000000000')
        ->assertJsonMissingPath('error.details.notice.balance');

    $ledger->setLimit((string) $fixture['project']->getKey(), null, null, null, $admin);
    $ledger->setLimit((string) $fixture['project']->getKey(), (string) $fixture['api_key']->getKey(), '0.001', null, $admin);

    $this->signedBillingPost($path, $fixture['payload'])
        ->assertStatus(402)
        ->assertJsonPath('error.code', 'billing_api_key_limit_reached')
        ->assertJsonPath('error.details.notice.scope', 'api_key')
        ->assertJsonPath('error.details.notice.reason', 'limit_insufficient')
        ->assertJsonPath('error.details.notice.amount', '0.001000000000');

    expect(BillingReservation::query()->count())->toBe(0);
});

it('persists a company notice outside the rolled-back reservation transaction', function (): void {
    $fixture = $this->billingInternalTurn(fund: false);

    $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertStatus(402)
        ->assertJsonPath('error.code', 'billing_wallet_insufficient')
        ->assertJsonPath('error.details.notice.type', 'billing.credit_exhausted')
        ->assertJsonPath('error.details.notice.reason', 'credit_exhausted')
        ->assertJsonMissingPath('error.details.notice.available');

    expect(BillingReservation::query()->count())->toBe(0)
        ->and(BillingNotice::query()->count())->toBe(1);
});

it('quotes the shared catalog contract across the OpenRouter network and manufacturer providers', function (): void {
    $contract = $this->billingQuoteContract();
    $catalogModel = $contract['catalog_model'];
    $expected = $contract['expected'];
    $fixture = $this->billingInternalTurn(
        $catalogModel['pricing'],
        true,
        $catalogModel,
        $contract['invocation_provider'],
    );

    $response = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload']);

    $response
        ->assertSuccessful()
        ->assertJsonPath('data.currency', $expected['currency'])
        ->assertJsonPath('data.max_amount', $expected['max_amount'])
        ->assertJsonPath('data.max_tokens', $expected['max_tokens'])
        ->assertJsonPath('data.max_price.prompt', $expected['max_price']['prompt'])
        ->assertJsonPath('data.max_price.completion', $expected['max_price']['completion'])
        ->assertJsonPath('data.max_price.request', $expected['max_price']['request'])
        ->assertJsonMissingPath('data.max_price.total');

    expect($catalogModel['provider'])->toBe('openai')
        ->and($contract['invocation_provider'])->toBe('openrouter')
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('reserved_amount'))
        ->toBe($expected['max_amount']);
});

it('keeps tiny catalog rates exact in the reservation and per-million response', function (): void {
    $fixture = $this->billingInternalTurn(
        ['prompt' => '0.000000000001', 'completion' => '0.000000000001', 'request' => '0'],
        true,
        ['id' => 'openai/tiny-price-fixture', 'provider' => 'openai', 'max_completion_tokens' => 500],
    );

    $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '0.000000001500')
        ->assertJsonPath('data.max_price.prompt', '0.000001000000')
        ->assertJsonPath('data.max_price.completion', '0.000001000000')
        ->assertJsonPath('data.max_price.request', '0.000000000000');
});

it('fails closed for an unavailable catalog model', function (): void {
    $fixture = $this->billingInternalTurn();
    $fixture['model']->forceFill(['upstream_available' => false])->save();

    $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertStatus(503)
        ->assertJsonPath('error.code', 'billing_quote_unavailable');

    expect(BillingReservation::query()->count())->toBe(0);
});

it('fails closed for an unknown model instead of trusting configured tariffs', function (): void {
    $fixture = $this->billingInternalTurn();
    $unknownModel = 'openrouter/configured-but-not-catalogued';
    $fixture['invocation']->forceFill(['requested_model' => $unknownModel])->save();
    config()->set('billing.provider_tariffs.openrouter.'.$unknownModel, [
        'context_length' => 1000,
        'max_completion_tokens' => 500,
        'pricing' => ['prompt' => '0.000001', 'completion' => '0.000002', 'request' => '0'],
    ]);

    $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertStatus(503)
        ->assertJsonPath('error.code', 'billing_quote_unavailable');

    expect(BillingReservation::query()->count())->toBe(0);
});

it('omits malformed catalog prices without changing the median hold', function (): void {
    $fixture = $this->billingInternalTurn();
    $fixture['model']->forceFill([
        'pricing' => ['prompt' => 0.000001, 'completion' => '0.000002', 'request' => '0'],
    ])->save();

    $response = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload']);

    $response
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '0.002200000000')
        ->assertJsonPath('data.max_tokens', 100);
    $document = json_decode((string) $response->getContent(), flags: JSON_THROW_ON_ERROR);

    expect($document->data->max_price)->toBeInstanceOf(stdClass::class)
        ->and(get_object_vars($document->data->max_price))->toBe([])
        ->and(BillingReservation::query()->count())->toBe(1);
});

it('omits missing catalog prices without changing the median hold', function (): void {
    $fixture = $this->billingInternalTurn();
    $fixture['model']->forceFill(['pricing' => ['prompt' => '0.000001']])->save();

    $response = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload']);

    $response
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '0.002200000000')
        ->assertJsonPath('data.max_tokens', 100);
    $document = json_decode((string) $response->getContent(), flags: JSON_THROW_ON_ERROR);

    expect($document->data->max_price)->toBeInstanceOf(stdClass::class)
        ->and(get_object_vars($document->data->max_price))->toBe([])
        ->and(BillingReservation::query()->count())->toBe(1);
});

it('maps financial review to one minimal company budget notice for a reservation refusal', function (): void {
    $fixture = $this->billingInternalTurn();
    app(BillingWalletService::class)->requireFinancialReview(
        (string) $fixture['company']->getKey(),
        'financial_review_required',
    );

    $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertStatus(402)
        ->assertJsonPath('error.code', 'billing_financial_review_required')
        ->assertJsonPath('error.details.notice.type', 'billing.credit_exhausted')
        ->assertJsonPath('error.details.notice.reason', 'financial_review_required')
        ->assertJsonPath('error.details.notice.scope', 'company')
        ->assertJsonMissingPath('error.details.notice.amount')
        ->assertJsonMissingPath('error.details.notice.remaining');

    expect(BillingNotice::query()->count())->toBe(1);
});

it('rejects missing, mismatched and expired claim proof before reserving', function (): void {
    $fixture = $this->billingInternalTurn();
    $path = '/internal/v1/billing/reservations';
    $withoutClaim = $fixture['payload'];
    unset($withoutClaim['claim_token'], $withoutClaim['claim_fence']);

    $this->signedBillingPost($path, $withoutClaim)
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_source_unbound');

    $missingFence = $fixture['payload'];
    unset($missingFence['claim_fence']);
    $this->signedBillingPost($path, $missingFence)->assertUnprocessable();

    $wrongClaim = [...$fixture['payload'], 'claim_token' => 'claim_wrong'];
    $this->signedBillingPost($path, $wrongClaim)
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_source_unbound');

    $wrongFence = [...$fixture['payload'], 'claim_fence' => 3];
    $this->signedBillingPost($path, $wrongFence)
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_source_unbound');

    DB::table('execution_turn_journal')
        ->where('turn_id', $fixture['turn_id'])
        ->update(['lease_expires_at' => now()->subSecond()]);

    $this->signedBillingPost($path, $fixture['payload'])
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_source_unbound');

    expect(BillingReservation::query()->count())->toBe(0);
});

it('rejects owner lease and tenant scope mismatches', function (): void {
    $fixture = $this->billingInternalTurn();
    $path = '/internal/v1/billing/reservations';

    $this->signedBillingPost($path, [...$fixture['payload'], 'owner_token' => 'owner_wrong'])
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_source_mismatch');

    DB::table('ai_invocations')->where('id', $fixture['invocation']->getKey())
        ->update(['lease_expires_at' => now()->subSecond()]);

    $this->signedBillingPost($path, $fixture['payload'])
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_source_unbound');

    $otherProject = Project::factory()->create(['company_id' => $fixture['company']->getKey()]);
    $this->signedBillingPost($path, [...$fixture['payload'], 'project_id' => $otherProject->getKey()])
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_source_mismatch');

    expect(BillingReservation::query()->count())->toBe(0);
});

it('requires live wiki-operation and file-attempt fences before reserving', function (): void {
    $fixture = $this->billingInternalWikiAttempt();
    $path = '/internal/v1/billing/reservations';

    $this->signedBillingPost($path, $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.status', 'held');

    DB::table('wiki_file_attempts')->where('id', $fixture['file_attempt_id'])
        ->update(['lease_expires_at' => now()->subSecond()]);

    $this->signedBillingPost($path, $fixture['payload'])
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_source_unbound');

    expect(BillingReservation::query()->count())->toBe(1);
});

it('rejects a tampered HMAC before reaching the reservation action', function (): void {
    $fixture = $this->billingInternalTurn();
    $path = '/internal/v1/billing/reservations';

    $this->signedBillingPost($path, $fixture['payload'], [
        BillingInternalSignature::HEADER_SIGNATURE => str_repeat('0', 64),
    ])
        ->assertUnauthorized()
        ->assertJsonPath('error.code', 'billing_internal_signature_invalid');

    expect(BillingReservation::query()->count())->toBe(0);
});

it('refuses new reservations when billing is disabled while keeping signature verification isolated', function (): void {
    $fixture = $this->billingInternalTurn();
    config()->set('billing.enabled', false);

    $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertStatus(503)
        ->assertJsonPath('error.code', 'billing_service_unavailable');

    expect(BillingReservation::query()->count())->toBe(0);
});
