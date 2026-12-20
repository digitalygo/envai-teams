<?php

declare(strict_types=1);

use App\Models\BillingReservation;
use App\Models\BillingWallet;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\BillingWalletService;
use App\Services\Billing\Money;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Log;
use Tests\Support\BillingFixtures;
use Tests\Support\BillingInternalFixtures;
use Tests\Support\BillingInternalRequests;

uses(BillingFixtures::class, BillingInternalFixtures::class, BillingInternalRequests::class);

beforeEach(function (): void {
    config()->set('billing.enabled', true);
    $this->reserveOpenRouterCall = function (): array {
        $fixture = $this->billingInternalTurn(seedMedian: false);
        $fixture['model']->forceFill(['catalog_metadata' => [
            'revision' => str_repeat('a', 40),
            'routing_only' => ['example'],
            'rates_per_million' => ['prompt' => '1', 'completion' => '2', 'input_cache_read' => '0.5'],
        ]])->save();
        $id = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
            ->assertSuccessful()->assertJsonPath('data.max_amount', '1.000000000000')->json('data.reservation_id');

        return [$fixture, BillingReservation::query()->findOrFail($id), '/internal/v1/billing/reservations/'.$id.'/settle'];
    };
});

it('settles one OpenRouter response at the exact higher usable amount and replays once', function (?string $cost, string $currency, string $provenance, array $overrides, string $charge): void {
    [$fixture, $record, $path] = ($this->reserveOpenRouterCall)();
    $units = [...['input_tokens' => 3, 'output_tokens' => 1, 'cached_read_tokens' => 1, 'cached_write_tokens' => 0], ...$overrides];
    $observation = $this->billingObservation($fixture['invocation'], $cost, $currency, $provenance, 'response', units: $units);
    $payload = [...$fixture['payload'], 'observation_id' => $observation->getKey()];
    $this->signedBillingPost($path, $payload)->assertSuccessful()->assertJsonPath('data.status', 'settled');
    $this->signedBillingPost($path, $fixture['payload'])->assertSuccessful()->assertJsonPath('data.status', 'settled');

    $source = $provenance === 'provider_reported' && $currency !== 'GBP' ? $cost : null;
    $wallet = BillingWallet::query()->where('company_id', $fixture['company']->getKey())->sole();
    $movements = DB::table('billing_transactions')->where('reservation_id', $record->getKey())->get();
    expect($record->refresh()->settled_amount)->toBe($charge)
        ->and($record->source_amount)->toBe($source)
        ->and($record->source_currency)->toBe($observation->currency)
        ->and($record->settlement_source_id)->toBe($observation->getKey())
        ->and($record->settlement_key)->toBe('usage:'.$observation->getKey())
        ->and($observation->refresh()->amount)->toBe($cost)
        ->and($observation->provenance)->toBe($provenance)
        ->and($wallet->balance_amount)->toBe(Money::fromDecimal('1')->subtract(Money::fromDecimal($charge))->toDecimalString())
        ->and($wallet->reserved_amount)->toBe('0.000000000000')
        ->and($movements)->toHaveCount($charge === '0.000000000000' ? 0 : 1);
    if ($movements->isNotEmpty()) {
        expect($movements->sole()->currency)->toBe('EUR')
            ->and($movements->sole()->source_amount)->toBe($source)
            ->and($movements->sole()->usage_cost_observation_id)->toBe($observation->getKey());
    }
})->with([
    'explicit zero wins' => ['0.000000000000', 'USD', 'provider_reported', [], '0.000000000000'],
    'one quantum above' => ['0.000004500001', 'USD', 'provider_reported', [], '0.000004500001'],
    'one quantum below' => ['0.000004499999', 'EUR', 'provider_reported', [], '0.000004500000'],
    'equal' => ['0.000004500000', 'USD', 'provider_reported', [], '0.000004500000'],
    'positive and incomplete' => ['0.000000000001', 'USD', 'provider_reported', ['output_tokens' => null], '0.000000000001'],
    'positive and unpriced writes' => ['0.000000000001', 'USD', 'provider_reported', ['cached_write_tokens' => 1], '0.000000000001'],
    'missing supplier cost' => [null, 'USD', 'unknown', [], '0.000004500000'],
    'unsupported supplier currency' => ['5.000000000000', 'GBP', 'provider_reported', [], '0.000004500000'],
    'non-provider zero is not explicit zero' => ['0.000000000000', 'USD', 'tariff_calculated', [], '0.000004500000'],
    'actual zero counts' => [null, 'USD', 'unknown', ['input_tokens' => 0, 'cached_read_tokens' => 0, 'output_tokens' => 0], '0.000000000000'],
]);

it('keeps unresolved OpenRouter holds and distinguishes missing pricing from incomplete usage', function (array $units, string $reason): void {
    [$fixture, $record] = ($this->reserveOpenRouterCall)();
    $this->billingObservation($fixture['invocation'], null, provenance: 'unknown', units: $units);
    $result = app(BillingLedger::class)->settle($record->getKey());
    expect($result->reason)->toBe($reason)
        ->and($record->refresh()->status)->toBe('unknown')
        ->and($record->settled_amount)->toBeNull()
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('reserved_amount'))->toBe('1.000000000000');
})->with([
    'missing cache' => [['input_tokens' => 3, 'output_tokens' => 1], 'unknown_cost'],
    'inconsistent cache' => [['input_tokens' => 3, 'output_tokens' => 1, 'cached_read_tokens' => 4, 'cached_write_tokens' => 0], 'unknown_cost'],
    'no applicable write rate' => [['input_tokens' => 3, 'output_tokens' => 1, 'cached_read_tokens' => 0, 'cached_write_tokens' => 1], 'missing_pricing'],
]);

it('reports missing pricing internally without changing the unknown settlement response', function (?int $output, bool $loggerUnavailable): void {
    [$fixture, $record, $path] = ($this->reserveOpenRouterCall)();
    $units = ['input_tokens' => 3, 'output_tokens' => $output, 'cached_read_tokens' => 0, 'cached_write_tokens' => 1];
    $this->billingObservation($fixture['invocation'], null, provenance: 'unknown', units: $units);
    $log = Log::spy();
    if ($loggerUnavailable) {
        $log->shouldReceive('warning')->once()->andThrow(new RuntimeException('Logger unavailable'));
    }

    $this->signedBillingPost($path, $fixture['payload'])->assertSuccessful()->assertExactJson([
        'data' => ['reservation_id' => $record->getKey(), 'status' => 'unknown', 'notices' => []],
    ]);
    if ($output === null) {
        $log->shouldNotHaveReceived('warning');
    } else {
        $log->shouldHaveReceived('warning')->with('billing_settlement_pending', [
            'reason' => 'missing_pricing', 'reservation_id' => $record->getKey(),
        ])->once();
    }
})->with([
    'missing output' => [null, false],
    'missing write rate' => [1, false],
    'missing write rate and logger unavailable' => [1, true],
]);

it('does not borrow a live OpenRouter tariff when the frozen revision is invalid', function (): void {
    [$fixture, $record] = ($this->reserveOpenRouterCall)();
    $invocation = $fixture['invocation']->refresh();
    $metadata = $invocation->metadata;
    unset($metadata['billing_tariff']['revision']);
    $invocation->forceFill(['metadata' => $metadata])->save();
    $units = ['input_tokens' => 3, 'output_tokens' => 1, 'cached_read_tokens' => 0, 'cached_write_tokens' => 0];
    $this->billingObservation($invocation, null, provenance: 'unknown', units: $units);
    expect(app(BillingLedger::class)->settle($record->getKey())->reason)->toBe('missing_pricing')
        ->and($record->refresh()->settled_amount)->toBeNull();
});

it('preserves a posted historical OpenRouter debit until a different canonical observation replaces it', function (): void {
    [$fixture, $record, $path] = ($this->reserveOpenRouterCall)();
    $units = ['input_tokens' => 1, 'output_tokens' => 0, 'cached_read_tokens' => 0, 'cached_write_tokens' => 0];
    $old = $this->billingObservation($fixture['invocation'], '0.30', observedAt: CarbonImmutable::now()->subMinute(), units: $units);
    $key = 'usage:'.$old->getKey();
    $wallets = app(BillingWalletService::class);
    $debit = Money::fromDecimal('0.000001');
    $wallet = $wallets->apply($wallets->lockOrCreate($record->company_id), $debit->negate(), Money::fromDecimal('1')->negate());
    $wallets->postMovement(
        $wallet, 'consumption', $debit->negate(), 'settle:'.$record->getKey().':'.$key, now()->toIso8601String(),
        $record->project_id, $record->api_key_id, $record->getKey(), null, $old->getKey(), Money::fromDecimal('0.30'), 'USD', 'usage_cost_observation', $old->getKey(),
    );
    $record->forceFill([
        'status' => 'settled', 'settled_at' => now(), 'settled_amount' => $debit->toDecimalString(),
        'source_amount' => '0.30', 'source_currency' => 'USD', 'settlement_key' => $key, 'settlement_source_id' => $old->getKey(),
    ])->save();

    $retry = [...$fixture['payload'], 'observation_id' => $old->getKey()];
    $this->signedBillingPost($path, $retry)->assertSuccessful();
    expect($wallet->refresh()->balance_amount)->toBe('0.999999000000')
        ->and($record->refresh()->settled_amount)->toBe('0.000001000000')
        ->and($record->source_amount)->toBe('0.300000000000');

    $new = $this->billingObservation($fixture['invocation'], '0.50', units: $units);
    $this->signedBillingPost($path, $retry)->assertStatus(409)->assertJsonPath('error.code', 'billing_settlement_mismatch');
    $this->signedBillingPost($path, $fixture['payload'])->assertSuccessful();
    $this->signedBillingPost($path, $fixture['payload'])->assertSuccessful();
    expect($wallet->refresh()->balance_amount)->toBe('0.500000000000')
        ->and($record->refresh()->settlement_source_id)->toBe($new->getKey())
        ->and(DB::table('billing_transactions')->where('reservation_id', $record->getKey())->pluck('amount', 'kind')->all())
        ->toEqual(['consumption' => '-0.000001000000', 'consumption_adjustment' => '-0.499999000000']);
});

it('reconciles an unknown OpenRouter hold to catalog usage then credits a late verified zero once', function (): void {
    [$fixture, $record, $path] = ($this->reserveOpenRouterCall)();
    $this->signedBillingPost($path, [...$fixture['payload'], 'observation_id' => 'ucob_missing'])
        ->assertStatus(409)->assertJsonPath('error.code', 'billing_settlement_mismatch');
    $this->signedBillingPost($path, $fixture['payload'])->assertSuccessful()->assertJsonPath('data.status', 'unknown');
    $units = ['input_tokens' => 1, 'output_tokens' => 0, 'cached_read_tokens' => 0, 'cached_write_tokens' => 0];
    $this->billingObservation($fixture['invocation'], null, provenance: 'unknown', units: $units);
    $this->signedBillingPost($path, $fixture['payload'])->assertSuccessful()->assertJsonPath('data.status', 'settled');
    expect($record->refresh()->settled_amount)->toBe('0.000001000000')->and($record->source_amount)->toBeNull();
    $zero = $this->billingObservation($fixture['invocation'], '0');
    $this->signedBillingPost($path, $fixture['payload'])->assertSuccessful();
    $this->signedBillingPost($path, $fixture['payload'])->assertSuccessful();
    expect($record->refresh()->settlement_source_id)->toBe($zero->getKey())
        ->and($record->settled_amount)->toBe('0.000000000000')
        ->and(BillingWallet::query()->where('company_id', $record->company_id)->value('balance_amount'))->toBe('1.000000000000')
        ->and(DB::table('billing_transactions')->where('reservation_id', $record->getKey())->count())->toBe(2);
});

it('settles the canonical provider observation after key revocation and lease expiry', function (): void {
    $fixture = $this->billingInternalTurn();
    $reserve = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])->assertSuccessful();
    $reservationId = $reserve->json('data.reservation_id');
    $provider = $this->billingObservation($fixture['invocation'], '0.003000000000', 'USD', 'provider_reported', 'provider', CarbonImmutable::now('UTC')->subMinutes(3));
    $stale = $this->billingObservation($fixture['invocation'], '0.006000000000', 'USD', 'tariff_calculated', 'tariff', CarbonImmutable::now('UTC')->subMinutes(2));
    $this->billingObservation($fixture['invocation'], null, 'USD', 'unknown', 'unknown', CarbonImmutable::now('UTC')->subMinute());
    $fixture['api_key']->forceFill(['revoked_at' => now()])->save();
    DB::table('ai_invocations')->where('id', $fixture['invocation']->getKey())
        ->update(['lease_expires_at' => now()->subSecond()]);

    $path = '/internal/v1/billing/reservations/'.$reservationId.'/settle';

    $this->signedBillingPost($path, [...$fixture['payload'], 'observation_id' => (string) $stale->getKey()])
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_settlement_mismatch');

    $settled = $this->signedBillingPost($path, [...$fixture['payload'], 'observation_id' => (string) $provider->getKey()]);

    $settled
        ->assertSuccessful()
        ->assertJsonPath('data.reservation_id', $reservationId)
        ->assertJsonPath('data.status', 'settled')
        ->assertJsonPath('data.notices', []);

    expect(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('balance_amount'))
        ->toBe('0.997000000000')
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('reserved_amount'))
        ->toBe('0.000000000000');

    $this->signedBillingPost($path, [...$fixture['payload'], 'observation_id' => (string) $provider->getKey()])
        ->assertSuccessful()
        ->assertJsonPath('data.status', 'settled');

    expect(BillingReservation::query()->whereKey($reservationId)->value('settled_amount'))
        ->toBe('0.003000000000');
});

it('settles an observed zero cost instead of charging the minimum quote hold', function (): void {
    $fixture = $this->billingInternalTurn(['prompt' => '0', 'completion' => '0', 'request' => '0']);
    $reserve = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '0.000000000001');
    $reservationId = $reserve->json('data.reservation_id');
    $zero = $this->billingObservation($fixture['invocation'], '0', 'USD', 'provider_reported', 'actual-zero');

    $this->signedBillingPost(
        '/internal/v1/billing/reservations/'.$reservationId.'/settle',
        [...$fixture['payload'], 'observation_id' => (string) $zero->getKey()],
    )
        ->assertSuccessful()
        ->assertJsonPath('data.status', 'settled');

    expect(BillingReservation::query()->whereKey($reservationId)->value('settled_amount'))
        ->toBe('0.000000000000')
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('balance_amount'))
        ->toBe('1.000000000000');
});

it('returns a correlated company notice when settlement consumes the remaining credit', function (): void {
    $fixture = $this->billingInternalTurn();
    DB::table('billing_wallets')->where('company_id', $fixture['company']->getKey())
        ->update(['balance_amount' => '0.002200000000']);
    $reserve = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])->assertSuccessful();
    $reservationId = $reserve->json('data.reservation_id');
    $threshold = $this->billingObservation($fixture['invocation'], '0.002200000000', 'USD', 'provider_reported', 'threshold');

    $this->signedBillingPost(
        '/internal/v1/billing/reservations/'.$reservationId.'/settle',
        [...$fixture['payload'], 'observation_id' => (string) $threshold->getKey()],
    )
        ->assertSuccessful()
        ->assertJsonPath('data.status', 'settled')
        ->assertJsonPath('data.notices.0.type', 'billing.credit_exhausted')
        ->assertJsonPath('data.notices.0.reason', 'credit_exhausted')
        ->assertJsonPath('data.notices.0.scope', 'company')
        ->assertJsonMissingPath('data.notices.0.balance');
});

it('returns project then key cap notices at actual settlement thresholds', function (): void {
    $fixture = $this->billingInternalTurn();
    $admin = $this->billingAdmin($fixture['company']);
    $ledger = app(BillingLedger::class);
    $ledger->setLimit((string) $fixture['project']->getKey(), null, '0.0022', null, $admin);
    $ledger->setLimit((string) $fixture['project']->getKey(), (string) $fixture['api_key']->getKey(), '0.0022', null, $admin);
    $reserve = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])->assertSuccessful();
    $reservationId = $reserve->json('data.reservation_id');
    $threshold = $this->billingObservation($fixture['invocation'], '0.002200000000', 'USD', 'provider_reported', 'cap-threshold');

    $this->signedBillingPost(
        '/internal/v1/billing/reservations/'.$reservationId.'/settle',
        [...$fixture['payload'], 'observation_id' => (string) $threshold->getKey()],
    )
        ->assertSuccessful()
        ->assertJsonPath('data.notices.0.type', 'billing.limit_reached')
        ->assertJsonPath('data.notices.0.scope', 'project')
        ->assertJsonPath('data.notices.1.scope', 'api_key')
        ->assertJsonPath('data.notices.0.amount', '0.002200000000')
        ->assertJsonPath('data.notices.0.remaining', '0.000000000000');
});

it('keeps an unknown hold reserved and never releases it by elapsed time', function (): void {
    $fixture = $this->billingInternalTurn();
    $reserve = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])->assertSuccessful();
    $reservationId = $reserve->json('data.reservation_id');
    $path = '/internal/v1/billing/reservations/'.$reservationId.'/settle';

    $this->signedBillingPost($path, $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.status', 'unknown');

    expect(BillingReservation::query()->whereKey($reservationId)->value('status'))->toBe('unknown')
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('reserved_amount'))
        ->toBe('0.002200000000');

    $fixture['api_key']->forceFill(['revoked_at' => now()])->save();
    DB::table('ai_invocations')->where('id', $fixture['invocation']->getKey())
        ->update(['lease_expires_at' => now()->subSecond()]);
    DB::table('execution_turn_journal')->where('turn_id', $fixture['turn_id'])
        ->update(['lease_expires_at' => now()->subSecond()]);
    $this->travel(3)->days();
    $this->signedBillingPost($path, $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.status', 'unknown');

    expect(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('reserved_amount'))
        ->toBe('0.002200000000');
});

it('rejects a settlement identity mismatch without accepting a caller-declared cost', function (): void {
    $fixture = $this->billingInternalTurn();
    $reserve = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])->assertSuccessful();
    $reservationId = $reserve->json('data.reservation_id');
    $path = '/internal/v1/billing/reservations/'.$reservationId.'/settle';

    $this->signedBillingPost($path, [...$fixture['payload'], 'actual_amount' => '0.000000000001'])
        ->assertUnprocessable();

    $this->signedBillingPost($path, [...$fixture['payload'], 'api_key_id' => 'key_other'])
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_source_mismatch');

    expect(BillingReservation::query()->whereKey($reservationId)->value('status'))->toBe('held');
});
