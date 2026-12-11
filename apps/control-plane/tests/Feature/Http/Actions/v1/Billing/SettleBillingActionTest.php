<?php

declare(strict_types=1);

use App\Models\BillingReservation;
use App\Models\BillingWallet;
use App\Services\Billing\BillingLedger;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;
use Tests\Support\BillingFixtures;
use Tests\Support\BillingInternalFixtures;
use Tests\Support\BillingInternalRequests;

uses(BillingFixtures::class, BillingInternalFixtures::class, BillingInternalRequests::class);

beforeEach(function (): void {
    config()->set('billing.enabled', true);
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
