<?php

declare(strict_types=1);

use App\Models\BillingReservation;
use App\Models\BillingTopup;
use App\Models\BillingWallet;
use App\Services\Billing\BillingException;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\BillingWalletService;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;
use Tests\Support\BillingFixtures;
use Tests\Support\BillingInternalFixtures;
use Tests\Support\BillingInternalRequests;

uses(BillingFixtures::class, BillingInternalFixtures::class, BillingInternalRequests::class);

beforeEach(function (): void {
    config()->set('billing.enabled', true);
});

it('locks and reconciles an existing wallet after the company tombstone', function (): void {
    $company = $this->billingCompany();
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));
    $wallet = BillingWallet::query()->where('company_id', $company->getKey())->sole();

    $company->delete();

    $locked = DB::transaction(fn (): BillingWallet => app(BillingWalletService::class)->lockOrCreate((string) $company->getKey()));

    expect($locked->getKey())->toBe($wallet->getKey())
        ->and($locked->company_id)->toBe($company->getKey())
        ->and($this->billingException(fn (): mixed => DB::transaction(
            fn (): BillingWallet => app(BillingWalletService::class)->lockOrCreate('cmp_missing_wallet_company'),
        ))->errorCode)->toBe('billing_company_not_found');
});

it('settles an existing reservation after the project and company tombstones', function (): void {
    $fixture = $this->billingInternalTurn();
    $reserved = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful();
    $reservationId = $reserved->json('data.reservation_id');
    $provider = $this->billingObservation(
        $fixture['invocation'],
        '0.003000000000',
        'USD',
        'provider_reported',
        'provider',
        CarbonImmutable::now('UTC'),
    );

    $fixture['project']->delete();
    $fixture['company']->delete();

    $this->signedBillingPost(
        '/internal/v1/billing/reservations/'.$reservationId.'/settle',
        [...$fixture['payload'], 'observation_id' => (string) $provider->getKey()],
    )
        ->assertSuccessful()
        ->assertJsonPath('data.status', 'settled');

    expect(BillingReservation::query()->whereKey($reservationId)->value('settled_amount'))
        ->toBe('0.003000000000')
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('balance_amount'))
        ->toBe('0.997000000000')
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('reserved_amount'))
        ->toBe('0.000000000000');
});

it('keeps new reservation and admission denied after the company tombstone', function (): void {
    $fixture = $this->billingInternalTurn();
    $fixture['company']->delete();

    $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertNotFound()
        ->assertJsonPath('error.code', 'billing_project_not_found');

    $this->signedBillingPost('/internal/v1/billing/admissions/check', [
        'project_id' => $fixture['project']->getKey(),
        'api_key_id' => $fixture['api_key']->getKey(),
        'workspace_id' => $fixture['workspace']->getKey(),
        'chat_id' => $fixture['chat']->getKey(),
    ])
        ->assertNotFound()
        ->assertJsonPath('error.code', 'billing_project_not_found');

    expect(BillingReservation::query()->count())->toBe(0);
});

it('keeps a new reservation denied after the project tombstone', function (): void {
    $fixture = $this->billingInternalTurn();
    $fixture['project']->delete();

    $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertNotFound()
        ->assertJsonPath('error.code', 'billing_project_not_found');

    expect(BillingReservation::query()->count())->toBe(0);
});

it('credits and reverses a paid topup on an existing wallet after the company tombstone', function (): void {
    $company = $this->billingCompany();
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));
    $company->delete();

    $topup = $ledger->creditTopup($this->verifiedTopup($company, '10.00'));
    $reversed = $ledger->reverseTopup($topup->id, 'reverse:tombstone', 'dispute');

    expect($topup->status)->toBe(BillingTopup::STATUS_PAID)
        ->and($reversed->status)->toBe(BillingTopup::STATUS_REVERSED)
        ->and(BillingWallet::query()->where('company_id', $company->getKey())->value('balance_amount'))
        ->toBe('1.000000000000');
});

it('does not create a new wallet for a paid topup after the company tombstone', function (): void {
    $company = $this->billingCompany();
    $ledger = app(BillingLedger::class);
    $company->delete();

    try {
        $ledger->creditTopup($this->verifiedTopup($company, '10.00'));
        $this->fail('Expected the paid topup to be refused.');
    } catch (BillingException $exception) {
        expect($exception->errorCode)->toBe('billing_company_not_found')
            ->and($exception->status)->toBe(404);
    }

    expect(BillingWallet::query()->where('company_id', $company->getKey())->count())->toBe(0)
        ->and(BillingTopup::query()->where('company_id', $company->getKey())->count())->toBe(0);
});
