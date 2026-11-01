<?php

declare(strict_types=1);

use App\Models\BillingReservation;
use App\Models\BillingWallet;
use Illuminate\Support\Facades\DB;
use Tests\Support\BillingFixtures;
use Tests\Support\BillingInternalFixtures;
use Tests\Support\BillingInternalRequests;

uses(BillingFixtures::class, BillingInternalFixtures::class, BillingInternalRequests::class);

beforeEach(function (): void {
    config()->set('billing.enabled', true);
});

it('releases only a persisted provider-not-submitted reservation', function (): void {
    $fixture = $this->billingInternalTurn();
    $reserve = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])->assertSuccessful();
    $reservationId = $reserve->json('data.reservation_id');
    DB::table('ai_invocations')->where('id', $fixture['invocation']->getKey())->update([
        'status' => 'cancelled',
        'error_code' => 'provider_not_submitted',
        'finished_at' => now(),
    ]);
    $path = '/internal/v1/billing/reservations/'.$reservationId.'/release';

    $this->signedBillingPost($path, $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.reservation_id', $reservationId)
        ->assertJsonPath('data.status', 'released');

    expect(BillingReservation::query()->whereKey($reservationId)->value('status'))->toBe('released')
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('reserved_amount'))
        ->toBe('0.000000000000');

    $this->signedBillingPost($path, $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.status', 'released');
});

it('does not release an invocation without no-call proof', function (): void {
    $fixture = $this->billingInternalTurn();
    $reserve = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])->assertSuccessful();
    $reservationId = $reserve->json('data.reservation_id');

    $this->signedBillingPost('/internal/v1/billing/reservations/'.$reservationId.'/release', $fixture['payload'])
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_no_call_proof_missing');

    expect(BillingReservation::query()->whereKey($reservationId)->value('status'))->toBe('held')
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('reserved_amount'))
        ->toBe('0.002200000000');
});

it('keeps a reservation held when persisted provider evidence contradicts no-call status', function (): void {
    $fixture = $this->billingInternalTurn();
    $reserve = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])->assertSuccessful();
    $reservationId = $reserve->json('data.reservation_id');
    DB::table('ai_invocations')->where('id', $fixture['invocation']->getKey())->update([
        'status' => 'cancelled',
        'error_code' => 'provider_not_submitted',
        'provider_request_id' => 'provider-request-sent',
        'finished_at' => now(),
    ]);

    $this->signedBillingPost('/internal/v1/billing/reservations/'.$reservationId.'/release', $fixture['payload'])
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_no_call_proof_missing');

    expect(BillingReservation::query()->whereKey($reservationId)->value('status'))->toBe('held');
});

it('keeps a reservation held when any persisted cost observation contradicts no-call status', function (): void {
    $fixture = $this->billingInternalTurn();
    $reserve = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])->assertSuccessful();
    $reservationId = $reserve->json('data.reservation_id');
    DB::table('ai_invocations')->where('id', $fixture['invocation']->getKey())->update([
        'status' => 'cancelled',
        'error_code' => 'provider_not_submitted',
        'finished_at' => now(),
    ]);
    $this->billingObservation($fixture['invocation'], '0.001000000000', 'USD', 'provider_reported');

    $this->signedBillingPost('/internal/v1/billing/reservations/'.$reservationId.'/release', $fixture['payload'])
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_no_call_proof_missing');

    expect(BillingReservation::query()->whereKey($reservationId)->value('status'))->toBe('held');
});

it('rejects caller-supplied release reasons', function (): void {
    $fixture = $this->billingInternalTurn();
    $reserve = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])->assertSuccessful();
    $reservationId = $reserve->json('data.reservation_id');

    $this->signedBillingPost('/internal/v1/billing/reservations/'.$reservationId.'/release', [...$fixture['payload'], 'reason' => 'client_cancelled'])
        ->assertUnprocessable();

    expect(BillingReservation::query()->whereKey($reservationId)->value('status'))->toBe('held');
});
