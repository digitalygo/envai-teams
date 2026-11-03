<?php

declare(strict_types=1);

use App\Models\BillingReservation;
use App\Models\BillingWallet;
use App\Models\UsageCostObservation;
use Carbon\CarbonImmutable;
use Illuminate\Testing\TestResponse;
use Tests\Support\BillingFixtures;
use Tests\Support\BillingInternalFixtures;
use Tests\Support\BillingInternalRequests;

uses(BillingFixtures::class, BillingInternalFixtures::class, BillingInternalRequests::class);

beforeEach(function (): void {
    config()->set('billing.enabled', true);
});

function toolQuoteExaTariff(): array
{
    return [
        'id' => 'exa-search',
        'version' => '2027-01',
        'unit' => 'requests',
        'currency' => 'USD',
        'unit_price' => '0.005',
        'max_units' => '1',
    ];
}

function toolQuoteSpriteTariff(string $cpuPrice = '0.000000020000', string $ramPrice = '0.000000010000'): array
{
    return [
        'id' => 'fly-sprite-session',
        'version' => '2027-01',
        'currency' => 'USD',
        'cpu_ms_price' => $cpuPrice,
        'ram_gb_ms_price' => $ramPrice,
        'max_cpu_ms' => '3600000',
        'max_ram_gb_ms' => '1800000',
    ];
}

function toolQuoteInvocation(array $fixture, string $provider, string $operation): array
{
    $fixture['invocation']->forceFill([
        'provider' => $provider,
        'requested_model' => $operation,
    ])->save();

    return $fixture;
}

function assertEmptyToolMaxPriceObject(TestResponse $response): void
{
    $document = json_decode((string) $response->getContent(), flags: JSON_THROW_ON_ERROR);

    expect($document->data->max_price)->toBeInstanceOf(stdClass::class)
        ->and(get_object_vars($document->data->max_price))->toBe([]);
}

function assertToolLimits(TestResponse $response, int $maxPoweredMs): void
{
    $document = json_decode((string) $response->getContent(), flags: JSON_THROW_ON_ERROR);

    expect($document->data->tool_limits)->toBeInstanceOf(stdClass::class)
        ->and($document->data->tool_limits->max_powered_ms)->toBe($maxPoweredMs)
        ->and($document->data->tool_limits->cleanup_grace_ms)->toBe(5000);
}

function assertNoToolLimits(TestResponse $response): void
{
    $document = json_decode((string) $response->getContent(), flags: JSON_THROW_ON_ERROR);

    expect(property_exists($document->data, 'tool_limits'))->toBeFalse();
}

it('reserves an explicit configured Exa operation and settles the provider raw USD cost', function (): void {
    config()->set('billing_tool_tariffs.exa.operations.search', toolQuoteExaTariff());
    $fixture = toolQuoteInvocation($this->billingInternalTurn(), 'exa', 'search');

    $reserved = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '0.005000000000')
        ->assertJsonPath('data.currency', 'EUR')
        ->assertJsonPath('data.max_tokens', 0)
        ->assertJsonPath('data.status', 'held');

    assertEmptyToolMaxPriceObject($reserved);
    assertNoToolLimits($reserved);

    $snapshot = $fixture['invocation']->fresh()->metadata['billing_tariff'];

    expect($snapshot['id'])->toBe('exa-search')
        ->and($snapshot['version'])->toBe('2027-01')
        ->and($snapshot['currency'])->toBe('USD')
        ->and($snapshot['unit'])->toBe('requests')
        ->and($snapshot['unit_price'])->toBe('0.005000000000')
        ->and($snapshot['max_units'])->toBe('1.000000000000')
        ->and($snapshot['max_amount'])->toBe('0.005000000000');

    $this->billingObservation($fixture['invocation'], '0.003000000000', 'USD', 'provider_reported', 'response');

    $this->signedBillingPost(
        '/internal/v1/billing/reservations/'.$reserved->json('data.reservation_id').'/settle',
        $fixture['payload'],
    )
        ->assertSuccessful()
        ->assertJsonPath('data.status', 'settled');

    expect(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('balance_amount'))
        ->toBe('0.997000000000')
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('reserved_amount'))
        ->toBe('0.000000000000');
});

it('keeps a configured tool quote canonical with an empty max_price object while the snapshot carries the tariff', function (): void {
    config()->set('billing_tool_tariffs.exa.operations.contents', [
        ...toolQuoteExaTariff(),
        'id' => 'exa-contents',
        'unit_price' => '0.002',
        'max_units' => '3',
    ]);
    $fixture = toolQuoteInvocation($this->billingInternalTurn(), 'exa', 'contents');

    $reserved = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '0.006000000000')
        ->assertJsonPath('data.currency', 'EUR')
        ->assertJsonPath('data.max_tokens', 0)
        ->assertJsonPath('data.status', 'held');

    assertEmptyToolMaxPriceObject($reserved);
    assertNoToolLimits($reserved);

    $snapshot = $fixture['invocation']->fresh()->metadata['billing_tariff'];

    expect($snapshot['id'])->toBe('exa-contents')
        ->and($snapshot['version'])->toBe('2027-01')
        ->and($snapshot['currency'])->toBe('USD')
        ->and($snapshot['operation'])->toBe('contents')
        ->and($snapshot['unit'])->toBe('requests')
        ->and($snapshot['unit_price'])->toBe('0.002000000000')
        ->and($snapshot['max_units'])->toBe('3.000000000000')
        ->and($snapshot['max_amount'])->toBe('0.006000000000');
});

it('fails closed when the Exa operation tariff is not configured', function (): void {
    config()->set('billing_tool_tariffs.exa.operations.search', null);
    $fixture = toolQuoteInvocation($this->billingInternalTurn(), 'exa', 'search');

    $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertStatus(503)
        ->assertJsonPath('error.code', 'billing_quote_unavailable');

    expect(UsageCostObservation::query()->count())->toBe(0);
});

it('settles Sprites from the tariff captured at reserve and never reprices an old session', function (): void {
    config()->set('billing_tool_tariffs.sprites.operations.sprite_session', toolQuoteSpriteTariff());
    $fixture = toolQuoteInvocation($this->billingInternalTurn(), 'sprites', 'sprite_session');

    $reserved = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '0.090000000000')
        ->assertJsonPath('data.currency', 'EUR')
        ->assertJsonPath('data.max_tokens', 0);

    assertEmptyToolMaxPriceObject($reserved);
    assertToolLimits($reserved, 3_600_000);

    $snapshot = $fixture['invocation']->fresh()->metadata['billing_tariff'];

    expect($snapshot['id'])->toBe('fly-sprite-session')
        ->and($snapshot['version'])->toBe('2027-01')
        ->and($snapshot['currency'])->toBe('USD')
        ->and($snapshot['cpu_ms_price'])->toBe('0.000000020000')
        ->and($snapshot['ram_gb_ms_price'])->toBe('0.000000010000')
        ->and($snapshot['max_cpu_ms'])->toBe('3600000.000000000000')
        ->and($snapshot['max_ram_gb_ms'])->toBe('1800000.000000000000')
        ->and($snapshot['max_amount'])->toBe('0.090000000000');

    $this->billingObservation(
        $fixture['invocation'],
        null,
        'USD',
        'unknown',
        'response',
        null,
        ['sprite_ms' => 1000, 'sprite_ram_gb_ms' => 500],
    );
    config()->set('billing_tool_tariffs.sprites.operations.sprite_session', toolQuoteSpriteTariff('0.001000000000', '0.001000000000'));
    $fixture['invocation']->forceFill(['status' => 'completed', 'finished_at' => now()])->save();

    $path = '/internal/v1/billing/reservations/'.$reserved->json('data.reservation_id').'/settle';

    $this->signedBillingPost($path, $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.status', 'settled');

    $derived = UsageCostObservation::query()
        ->where('invocation_id', $fixture['invocation']->getKey())
        ->where('provenance', 'tariff_calculated')
        ->sole();

    expect($derived->amount)->toBe('0.000025000000')
        ->and($derived->currency)->toBe('USD')
        ->and($derived->tariff_id)->toBe('fly-sprite-session')
        ->and($derived->tariff_version)->toBe('2027-01')
        ->and($derived->units)->toBe(['sprite_ms' => 1000, 'sprite_ram_gb_ms' => 500])
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('balance_amount'))
        ->toBe('0.999975000000');

    $this->signedBillingPost($path, $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.status', 'settled');

    expect(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('balance_amount'))
        ->toBe('0.999975000000')
        ->and(UsageCostObservation::query()->where('provenance', 'tariff_calculated')->count())->toBe(1);
});

it('keeps a Sprites hold unknown when the persisted units cannot be priced', function (): void {
    config()->set('billing_tool_tariffs.sprites.operations.sprite_exec', toolQuoteSpriteTariff());
    $fixture = toolQuoteInvocation($this->billingInternalTurn(), 'sprites', 'sprite_exec');

    $reserved = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '0.090000000000');

    $this->billingObservation(
        $fixture['invocation'],
        null,
        'USD',
        'unknown',
        'response',
        null,
        ['sprite_ms' => 1000],
    );
    $fixture['invocation']->forceFill(['status' => 'completed', 'finished_at' => now()])->save();

    $this->signedBillingPost(
        '/internal/v1/billing/reservations/'.$reserved->json('data.reservation_id').'/settle',
        $fixture['payload'],
    )
        ->assertSuccessful()
        ->assertJsonPath('data.status', 'unknown');

    expect(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('reserved_amount'))
        ->toBe('0.090000000000')
        ->and(UsageCostObservation::query()->where('provenance', 'tariff_calculated')->count())->toBe(0);
});

it('rejects a Sprite quote whose physical bound is not above the cleanup grace', function (): void {
    config()->set('billing_tool_tariffs.sprites.operations.sprite_session', [
        ...toolQuoteSpriteTariff(),
        'max_cpu_ms' => '5000',
        'max_ram_gb_ms' => '10000',
    ]);
    $fixture = toolQuoteInvocation($this->billingInternalTurn(), 'sprites', 'sprite_session');

    $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertStatus(503)
        ->assertJsonPath('error.code', 'billing_quote_unavailable');

    expect(BillingReservation::query()->count())->toBe(0)
        ->and(UsageCostObservation::query()->count())->toBe(0);
});

it('requires an exact integer Sprite powered bound', function (): void {
    config()->set('billing_tool_tariffs.sprites.operations.sprite_session', [
        ...toolQuoteSpriteTariff(),
        'max_cpu_ms' => '10000.000000000001',
        'max_ram_gb_ms' => '20000',
    ]);
    $fixture = toolQuoteInvocation($this->billingInternalTurn(), 'sprites', 'sprite_session');

    $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertStatus(503)
        ->assertJsonPath('error.code', 'billing_quote_unavailable');

    expect(BillingReservation::query()->count())->toBe(0);
});

it('keeps the tiny Sprite tariff numeric value in EUR identical to USD', function (): void {
    config()->set('billing_tool_tariffs.sprites.operations.sprite_session', [
        ...toolQuoteSpriteTariff('0.000000000001', '0.000000000001'),
        'max_cpu_ms' => '10000',
        'max_ram_gb_ms' => '5000',
    ]);
    $fixture = toolQuoteInvocation($this->billingInternalTurn(), 'sprites', 'sprite_session');

    $reserved = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.currency', 'EUR')
        ->assertJsonPath('data.max_amount', '0.000000015000')
        ->assertJsonPath('data.max_tokens', 0);

    assertToolLimits($reserved, 10_000);
});

it('books the actual cost above the captured maximum and signals the overrun', function (): void {
    config()->set('billing_tool_tariffs.sprites.operations.sprite_session', [
        ...toolQuoteSpriteTariff('0.000000001000', '0.000000001000'),
        'max_cpu_ms' => '10000',
        'max_ram_gb_ms' => '10000',
    ]);
    $fixture = toolQuoteInvocation($this->billingInternalTurn(), 'sprites', 'sprite_session');
    $reserved = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '0.000020000000');

    $this->billingObservation(
        $fixture['invocation'],
        null,
        'USD',
        'unknown',
        'response',
        null,
        ['sprite_ms' => 15000, 'sprite_ram_gb_ms' => 12000],
    );
    $fixture['invocation']->forceFill(['status' => 'completed', 'finished_at' => now()])->save();

    $this->signedBillingPost(
        '/internal/v1/billing/reservations/'.$reserved->json('data.reservation_id').'/settle',
        $fixture['payload'],
    )
        ->assertSuccessful()
        ->assertJsonPath('data.status', 'settled');

    $derived = UsageCostObservation::query()
        ->where('invocation_id', $fixture['invocation']->getKey())
        ->where('provenance', 'tariff_calculated')
        ->sole();

    expect($derived->amount)->toBe('0.000027000000')
        ->and($derived->units)->toBe(['sprite_ms' => 15000, 'sprite_ram_gb_ms' => 12000])
        ->and($derived->formula['overrun'])->toBeTrue()
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('balance_amount'))
        ->toBe('0.999973000000')
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('reserved_amount'))
        ->toBe('0.000000000000');
});

it('does not materialise a tariff from an outcome_unknown Sprite invocation', function (): void {
    config()->set('billing_tool_tariffs.sprites.operations.sprite_session', toolQuoteSpriteTariff());
    $fixture = toolQuoteInvocation($this->billingInternalTurn(), 'sprites', 'sprite_session');
    $reserved = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful();

    $this->billingObservation(
        $fixture['invocation'],
        null,
        'USD',
        'unknown',
        'response',
        null,
        ['sprite_ms' => 15000, 'sprite_ram_gb_ms' => 12000],
    );
    $fixture['invocation']->forceFill([
        'status' => 'outcome_unknown',
        'error_code' => 'provider_outcome_unknown',
        'finished_at' => now(),
    ])->save();

    $this->signedBillingPost(
        '/internal/v1/billing/reservations/'.$reserved->json('data.reservation_id').'/settle',
        $fixture['payload'],
    )
        ->assertSuccessful()
        ->assertJsonPath('data.status', 'unknown');

    expect(UsageCostObservation::query()->where('provenance', 'tariff_calculated')->count())->toBe(0)
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('reserved_amount'))
        ->toBe('0.090000000000');
});

it('does not materialise a tariff from an owner lease expired Sprite invocation', function (): void {
    config()->set('billing_tool_tariffs.sprites.operations.sprite_session', toolQuoteSpriteTariff());
    $fixture = toolQuoteInvocation($this->billingInternalTurn(), 'sprites', 'sprite_session');
    $reserved = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful();

    $this->billingObservation(
        $fixture['invocation'],
        null,
        'USD',
        'unknown',
        'response',
        null,
        ['sprite_ms' => 15000, 'sprite_ram_gb_ms' => 12000],
    );
    $fixture['invocation']->forceFill([
        'status' => 'outcome_unknown',
        'error_code' => 'owner_lease_expired',
        'finished_at' => now(),
    ])->save();

    $this->signedBillingPost(
        '/internal/v1/billing/reservations/'.$reserved->json('data.reservation_id').'/settle',
        $fixture['payload'],
    )
        ->assertSuccessful()
        ->assertJsonPath('data.status', 'unknown');

    expect(UsageCostObservation::query()->where('provenance', 'tariff_calculated')->count())->toBe(0)
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('reserved_amount'))
        ->toBe('0.090000000000');
});

it('settles a failed Sprite command with completed provider units at the captured rate', function (): void {
    config()->set('billing_tool_tariffs.sprites.operations.sprite_session', toolQuoteSpriteTariff());
    $fixture = toolQuoteInvocation($this->billingInternalTurn(), 'sprites', 'sprite_session');
    $reserved = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful();

    $this->billingObservation(
        $fixture['invocation'],
        null,
        'USD',
        'unknown',
        'response',
        null,
        ['sprite_ms' => 1000, 'sprite_ram_gb_ms' => 500],
    );
    $fixture['invocation']->forceFill([
        'status' => 'failed',
        'error_code' => 'http_429',
        'finished_at' => now(),
    ])->save();

    $this->signedBillingPost(
        '/internal/v1/billing/reservations/'.$reserved->json('data.reservation_id').'/settle',
        $fixture['payload'],
    )
        ->assertSuccessful()
        ->assertJsonPath('data.status', 'settled');

    $derived = UsageCostObservation::query()
        ->where('invocation_id', $fixture['invocation']->getKey())
        ->where('provenance', 'tariff_calculated')
        ->sole();

    expect($derived->amount)->toBe('0.000025000000')
        ->and($derived->formula['overrun'])->toBeFalse();
});

it('prefers a provider reported cost to a later Sprite units observation', function (): void {
    config()->set('billing_tool_tariffs.sprites.operations.sprite_session', toolQuoteSpriteTariff());
    $fixture = toolQuoteInvocation($this->billingInternalTurn(), 'sprites', 'sprite_session');
    $reserved = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful();

    $provider = $this->billingObservation(
        $fixture['invocation'],
        '0.003000000000',
        'USD',
        'provider_reported',
        'provider',
        CarbonImmutable::now('UTC'),
    );
    $later = $this->billingObservation(
        $fixture['invocation'],
        null,
        'USD',
        'unknown',
        'response',
        CarbonImmutable::now('UTC')->addMinute(),
        ['sprite_ms' => 1000, 'sprite_ram_gb_ms' => 500],
    );
    $fixture['invocation']->forceFill(['status' => 'completed', 'finished_at' => now()])->save();

    $this->signedBillingPost(
        '/internal/v1/billing/reservations/'.$reserved->json('data.reservation_id').'/settle',
        [...$fixture['payload'], 'observation_id' => (string) $provider->getKey()],
    )
        ->assertSuccessful()
        ->assertJsonPath('data.status', 'settled');

    expect(UsageCostObservation::query()->where('provenance', 'tariff_calculated')->count())->toBe(0)
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('balance_amount'))
        ->toBe('0.997000000000');

    expect($later->fresh()->amount)->toBeNull();
});

it('reserves the shipped conservative Exa upper bound for the highest allowed request', function (): void {
    $fixture = toolQuoteInvocation($this->billingInternalTurn(), 'exa', 'search');

    $reserved = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '0.205000000000')
        ->assertJsonPath('data.currency', 'EUR');

    $snapshot = $fixture['invocation']->fresh()->metadata['billing_tariff'];

    expect($snapshot)->toMatchArray([
        'provider' => 'exa',
        'operation' => 'search',
        'id' => 'exa-search',
        'version' => 'exa-public-2026-11-v1',
        'currency' => 'USD',
        'unit' => 'requests',
        'unit_price' => '0.205000000000',
        'max_units' => '1.000000000000',
        'max_amount' => '0.205000000000',
    ]);

    $contents = toolQuoteInvocation($this->billingInternalTurn(), 'exa', 'contents');

    $this->signedBillingPost('/internal/v1/billing/reservations', $contents['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '0.030000000000');
});

it('reserves and settles the shipped temporary Sprite approximation with explicit metadata', function (): void {
    $fixture = toolQuoteInvocation($this->billingInternalTurn(), 'sprites', 'sprite_session');

    $reserved = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '0.004119600000')
        ->assertJsonPath('data.currency', 'EUR');

    assertToolLimits($reserved, 300_000);
    assertEmptyToolMaxPriceObject($reserved);

    $snapshot = $fixture['invocation']->fresh()->metadata['billing_tariff'];

    expect($snapshot['id'])->toBe('fly-sprite-session')
        ->and($snapshot['version'])->toBe('fly-2026-11-walltime-halfup12-v1')
        ->and($snapshot['cpu_ms_price'])->toBe('0.000000010694')
        ->and($snapshot['ram_gb_ms_price'])->toBe('0.000000006076')
        ->and($snapshot['max_cpu_ms'])->toBe('300000.000000000000')
        ->and($snapshot['max_ram_gb_ms'])->toBe('150000.000000000000')
        ->and($snapshot['approximation'])->toMatchArray([
            'basis' => 'temporary_wall_time_1cpu_512mb_v1',
            'storage' => 'omitted',
            'provider_reported' => false,
        ]);

    $this->billingObservation(
        $fixture['invocation'],
        null,
        'USD',
        'unknown',
        'response',
        null,
        ['sprite_ms' => 300000, 'sprite_ram_gb_ms' => 150000],
    );
    $fixture['invocation']->forceFill(['status' => 'completed', 'finished_at' => now()])->save();

    $this->signedBillingPost(
        '/internal/v1/billing/reservations/'.$reserved->json('data.reservation_id').'/settle',
        $fixture['payload'],
    )
        ->assertSuccessful()
        ->assertJsonPath('data.status', 'settled');

    $derived = UsageCostObservation::query()
        ->where('invocation_id', $fixture['invocation']->getKey())
        ->where('provenance', 'tariff_calculated')
        ->sole();

    expect($derived->amount)->toBe('0.004119600000')
        ->and($derived->formula['approximation'])->toMatchArray([
            'basis' => 'temporary_wall_time_1cpu_512mb_v1',
            'storage' => 'omitted',
            'provider_reported' => false,
        ])
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('balance_amount'))
        ->toBe('0.995880400000');
});

it('settles a legacy Sprite snapshot without approximation metadata unchanged', function (): void {
    config()->set('billing_tool_tariffs.sprites.operations.sprite_session', toolQuoteSpriteTariff());
    $fixture = toolQuoteInvocation($this->billingInternalTurn(), 'sprites', 'sprite_session');
    $reserved = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful();

    $this->billingObservation(
        $fixture['invocation'],
        null,
        'USD',
        'unknown',
        'response',
        null,
        ['sprite_ms' => 1000, 'sprite_ram_gb_ms' => 500],
    );
    $fixture['invocation']->forceFill(['status' => 'completed', 'finished_at' => now()])->save();

    $this->signedBillingPost(
        '/internal/v1/billing/reservations/'.$reserved->json('data.reservation_id').'/settle',
        $fixture['payload'],
    )
        ->assertSuccessful()
        ->assertJsonPath('data.status', 'settled');

    $derived = UsageCostObservation::query()
        ->where('invocation_id', $fixture['invocation']->getKey())
        ->where('provenance', 'tariff_calculated')
        ->sole();

    expect($derived->amount)->toBe('0.000025000000')
        ->and($derived->formula)->not->toHaveKey('approximation');
});

it('fails closed on a malformed Sprite approximation declaration', function (array $approximation): void {
    config()->set('billing_tool_tariffs.sprites.operations.sprite_session', [
        ...toolQuoteSpriteTariff(),
        'approximation' => $approximation,
    ]);
    $fixture = toolQuoteInvocation($this->billingInternalTurn(), 'sprites', 'sprite_session');

    $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertStatus(503)
        ->assertJsonPath('error.code', 'billing_quote_unavailable');

    expect(BillingReservation::query()->count())->toBe(0);
})->with([
    'missing storage and provider_reported' => [['basis' => 'broken']],
    'missing provider_reported' => [['basis' => 'temporary_wall_time_1cpu_512mb_v1', 'storage' => 'omitted']],
    'provider_reported not false' => [['basis' => 'temporary_wall_time_1cpu_512mb_v1', 'storage' => 'omitted', 'provider_reported' => true]],
]);
