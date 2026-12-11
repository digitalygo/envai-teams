<?php

declare(strict_types=1);

use App\Models\BillingReservation;
use App\Models\BillingTransaction;
use App\Models\BillingWallet;
use App\Services\Billing\BillingLedger;
use Carbon\CarbonImmutable;
use Illuminate\Support\Str;
use Tests\Support\BillingFixtures;

uses(BillingFixtures::class);

beforeEach(function (): void {
    config()->set('billing.enabled', true);
});

it('reports a zero wallet without creating a funded row', function (): void {
    $company = $this->billingCompany();

    $snapshot = app(BillingLedger::class)->walletSnapshot((string) $company->getKey());

    expect($snapshot->balance)->toBe('0.000000000000')
        ->and($snapshot->reserved)->toBe('0.000000000000')
        ->and($snapshot->available)->toBe('0.000000000000')
        ->and($snapshot->revision)->toBe(0)
        ->and($snapshot->enabled)->toBeTrue()
        ->and($snapshot->paymentsConfigured)->toBeFalse()
        ->and($snapshot->paymentMethodConfigured)->toBeFalse()
        ->and($snapshot->autoRecharge->enabled)->toBeFalse()
        ->and(BillingWallet::query()->where('company_id', $company->getKey())->count())->toBe(0);
});

it('charges 0.003 USD as 0.003 EUR and preserves the source observation', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey, $workspace] = $this->billingProject($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $turnId = 'turn_'.(string) Str::ulid();
    $invocation = $this->billingInvocation($project, $apiKey, $workspace, $turnId);
    $reservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnId),
        $this->billingSource($invocation),
        '0.005',
    );
    $observation = $this->billingObservation($invocation, '0.003', 'USD');
    $result = $ledger->settle($reservation->id, null, null, (string) $observation->getKey());

    $wallet = $ledger->walletSnapshot((string) $company->getKey());
    $consumption = BillingTransaction::query()
        ->where('kind', 'consumption')
        ->where('reservation_id', $reservation->id)
        ->firstOrFail();

    expect($result->chargedAmount)->toBe('0.003000000000')
        ->and($result->reservation->status)->toBe(BillingReservation::STATUS_SETTLED)
        ->and($result->sourceCurrency)->toBe('USD')
        ->and($wallet->balance)->toBe('0.997000000000')
        ->and($wallet->reserved)->toBe('0.000000000000')
        ->and($wallet->available)->toBe('0.997000000000')
        ->and($consumption->amount)->toBe('-0.003000000000')
        ->and($consumption->source_amount)->toBe('0.003000000000')
        ->and($consumption->source_currency)->toBe('USD')
        ->and($consumption->usage_cost_observation_id)->toBe($observation->getKey())
        ->and($observation->fresh()->amount)->toBe('0.003000000000')
        ->and($observation->fresh()->currency)->toBe('USD');
});

it('keeps an unknown hold across repeated settlement and releases only with no-call proof', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey, $workspace] = $this->billingProject($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $turnId = 'turn_'.(string) Str::ulid();
    $invocation = $this->billingInvocation($project, $apiKey, $workspace, $turnId);
    $reservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnId),
        $this->billingSource($invocation),
        '0.005',
    );
    $observation = $this->billingObservation($invocation, null, 'USD', 'unknown');

    $first = $ledger->settle($reservation->id, null, null, (string) $observation->getKey());
    $second = $ledger->settle($reservation->id, null, null, (string) $observation->getKey());

    expect($first->unknown)->toBeTrue()
        ->and($second->unknown)->toBeTrue()
        ->and($ledger->walletSnapshot((string) $company->getKey())->reserved)->toBe('0.005000000000')
        ->and(BillingTransaction::query()->where('kind', 'consumption')->count())->toBe(0);

    expect($this->billingException(fn (): mixed => $ledger->release($reservation->id, 'client_lost'))->errorCode)
        ->toBe('billing_no_call_proof_missing');

    $invocation->forceFill(['status' => 'cancelled', 'error_code' => 'provider_not_submitted'])->save();

    expect($this->billingException(fn (): mixed => $ledger->release($reservation->id, 'provider_not_submitted'))->errorCode)
        ->toBe('billing_no_call_proof_missing');

    $cleanTurn = 'turn_'.(string) Str::ulid();
    $clean = $this->billingInvocation($project, $apiKey, $workspace, $cleanTurn);
    $cleanReservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $cleanTurn),
        $this->billingSource($clean),
        '0.005',
    );
    $clean->forceFill(['status' => 'cancelled', 'error_code' => 'provider_not_submitted'])->save();
    $released = $ledger->release($cleanReservation->id, 'provider_not_submitted');
    $again = $ledger->release($cleanReservation->id, 'provider_not_submitted');

    expect($released->status)->toBe(BillingReservation::STATUS_RELEASED)
        ->and($again->status)->toBe(BillingReservation::STATUS_RELEASED)
        ->and($ledger->walletSnapshot((string) $company->getKey())->reserved)->toBe('0.005000000000')
        ->and(BillingReservation::query()->whereKey($reservation->id)->value('status'))->toBe(BillingReservation::STATUS_UNKNOWN)
        ->and(BillingTransaction::query()->where('kind', 'consumption')->count())->toBe(0);
});

it('settles a corrected canonical amount by differential without charging twice', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey, $workspace] = $this->billingProject($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $turnId = 'turn_'.(string) Str::ulid();
    $invocation = $this->billingInvocation($project, $apiKey, $workspace, $turnId);
    $reservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnId),
        $this->billingSource($invocation),
        '0.010',
    );
    $first = $this->billingObservation($invocation, '0.004', 'USD', 'provider_reported', 'obs_first', CarbonImmutable::now('UTC'));
    $initial = $ledger->settle($reservation->id, null, null, (string) $first->getKey());

    $second = $this->billingObservation($invocation, '0.006', 'USD', 'provider_reported', 'obs_second', CarbonImmutable::now('UTC')->addMinute());
    $corrected = $ledger->settle($reservation->id, null, null, (string) $second->getKey());
    $idempotent = $ledger->settle($reservation->id, null, null, (string) $second->getKey());

    expect($initial->chargedAmount)->toBe('0.004000000000')
        ->and($corrected->chargedAmount)->toBe('0.002000000000')
        ->and($idempotent->chargedAmount)->toBe('0.000000000000')
        ->and($ledger->walletSnapshot((string) $company->getKey())->balance)->toBe('0.994000000000');

    expect($this->billingException(fn (): mixed => $ledger->settle($reservation->id, null, null, (string) $first->getKey()))->errorCode)
        ->toBe('billing_settlement_mismatch')
        ->and($ledger->walletSnapshot((string) $company->getKey())->balance)->toBe('0.994000000000');

    $third = $this->billingObservation($invocation, '0.005', 'USD', 'provider_reported', 'obs_third', CarbonImmutable::now('UTC')->addMinutes(2));
    $decreased = $ledger->settle($reservation->id);

    $amounts = BillingTransaction::query()
        ->whereIn('kind', ['consumption', 'consumption_adjustment'])
        ->orderBy('id')
        ->pluck('amount')
        ->all();

    expect($decreased->chargedAmount)->toBe('-0.001000000000')
        ->and($amounts)->toBe(['-0.004000000000', '-0.002000000000', '0.001000000000'])
        ->and($ledger->walletSnapshot((string) $company->getKey())->balance)->toBe('0.995000000000')
        ->and(BillingReservation::query()->whereKey($reservation->id)->value('settled_amount'))->toBe('0.005000000000');
});

it('allows a technical negative balance but never a new reservation', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey, $workspace] = $this->billingProject($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '0.01'));

    $turnOne = 'turn_'.(string) Str::ulid();
    $first = $this->billingInvocation($project, $apiKey, $workspace, $turnOne);
    $reservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnOne),
        $this->billingSource($first),
        '0.005',
    );
    $observation = $this->billingObservation($first, '0.02', 'USD');
    $ledger->settle($reservation->id, null, null, (string) $observation->getKey());

    $wallet = $ledger->walletSnapshot((string) $company->getKey());
    $turnTwo = 'turn_'.(string) Str::ulid();
    $second = $this->billingInvocation($project, $apiKey, $workspace, $turnTwo);

    expect($wallet->balance)->toBe('-0.010000000000')
        ->and($wallet->available)->toBe('-0.010000000000');

    expect($this->billingException(fn (): mixed => $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnTwo),
        $this->billingSource($second),
        '0.001',
    ))->errorCode)->toBe('billing_wallet_insufficient');
});

it('returns the original reservation for an idempotent reserve and rejects a changed hold', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey, $workspace] = $this->billingProject($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $turnId = 'turn_'.(string) Str::ulid();
    $invocation = $this->billingInvocation($project, $apiKey, $workspace, $turnId);
    $context = $this->billingContext($company, $project, $apiKey, $workspace, $turnId);
    $source = $this->billingSource($invocation);

    $first = $ledger->reserve($context, $source, '0.005', 'reserve:test');
    $second = $ledger->reserve($context, $source, '0.005', 'reserve:test');

    expect($second->id)->toBe($first->id)
        ->and($ledger->walletSnapshot((string) $company->getKey())->reserved)->toBe('0.005000000000')
        ->and(BillingReservation::query()->count())->toBe(1);

    expect($this->billingException(fn (): mixed => $ledger->reserve($context, $source, '0.006', 'reserve:test'))->errorCode)
        ->toBe('billing_reservation_conflict');
});

it('rejects a source terminal before the provider call', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey, $workspace] = $this->billingProject($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $turnId = 'turn_'.(string) Str::ulid();
    $invocation = $this->billingInvocation($project, $apiKey, $workspace, $turnId, ['status' => 'completed']);

    expect($this->billingException(fn (): mixed => $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnId),
        $this->billingSource($invocation),
        '0.005',
    ))->errorCode)->toBe('billing_source_terminal');
});
