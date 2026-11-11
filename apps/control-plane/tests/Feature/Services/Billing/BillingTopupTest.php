<?php

declare(strict_types=1);

use App\Models\BillingTopup;
use App\Models\BillingTransaction;
use App\Models\Company;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\Data\VerifiedTopup;
use App\Services\Billing\TopupPricing;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use Tests\Support\BillingFixtures;

uses(BillingFixtures::class);

beforeEach(function (): void {
    config()->set('billing.enabled', true);
});

it('credits the nominal amount once and keeps fee and tax out of the wallet', function (): void {
    $company = $this->billingCompany();
    $ledger = app(BillingLedger::class);
    $quote = app(TopupPricing::class)->quote('100.00');
    $tax = '1.00';
    $verified = new VerifiedTopup(
        (string) $company->getKey(),
        'EUR',
        $quote->creditAmount,
        $quote->feeAmount,
        $quote->amountBeforeTax,
        $tax,
        '106.500000000000',
        $quote->creditMinor,
        $quote->feeMinor,
        $quote->amountBeforeTaxMinor,
        100,
        10650,
        550,
        (string) config('billing.topup.fee_policy_version'),
        null,
        'stripe_tax_calculated',
        'cs_test_'.(string) Str::ulid(),
        'pi_test_'.(string) Str::ulid(),
        null,
        false,
        'topup:'.(string) Str::ulid(),
        null,
        null,
    );

    $topup = $ledger->creditTopup($verified);
    $wallet = $ledger->walletSnapshot((string) $company->getKey());
    $credit = BillingTransaction::query()->where('kind', 'topup_credit')->firstOrFail();

    expect($topup->creditAmount)->toBe('100.000000000000')
        ->and($topup->subtotalAmount)->toBe('105.500000000000')
        ->and($topup->taxAmount)->toBe('1.000000000000')
        ->and($topup->totalAmount)->toBe('106.500000000000')
        ->and($wallet->balance)->toBe('100.000000000000')
        ->and($wallet->available)->toBe('100.000000000000')
        ->and($credit->amount)->toBe('100.000000000000')
        ->and($credit->source_amount)->toBe('100.000000000000');
});

it('credits once per payment object across duplicate and reordered notifications', function (): void {
    $company = $this->billingCompany();
    $ledger = app(BillingLedger::class);
    $first = $this->verifiedTopup($company, '10.00');

    $topup = $ledger->creditTopup($first);
    $duplicate = $ledger->creditTopup($first);

    $secondEvent = new VerifiedTopup(
        $first->companyId,
        $first->currency,
        $first->creditAmount,
        $first->feeAmount,
        $first->subtotalAmount,
        null,
        null,
        $first->creditMinor,
        $first->feeMinor,
        $first->subtotalMinor,
        null,
        null,
        $first->feeBps,
        $first->feePolicyVersion,
        null,
        $first->taxStatus,
        $first->stripeCheckoutSessionId,
        $first->stripePaymentIntentId,
        null,
        false,
        'different-event-key',
        null,
        null,
    );
    $reordered = $ledger->creditTopup($secondEvent);

    expect($duplicate->id)->toBe($topup->id)
        ->and($reordered->id)->toBe($topup->id)
        ->and(BillingTopup::query()->count())->toBe(1)
        ->and(BillingTransaction::query()->where('kind', 'topup_credit')->count())->toBe(1)
        ->and($ledger->walletSnapshot($first->companyId)->balance)->toBe('10.000000000000');
});

it('reverses a credit with a compensating movement without rewriting history', function (): void {
    $company = $this->billingCompany();
    $ledger = app(BillingLedger::class);
    $topup = $ledger->creditTopup($this->verifiedTopup($company, '100.00'));

    $reversed = $ledger->reverseTopup($topup->id, 'reverse:first', 'dispute');
    $again = $ledger->reverseTopup($topup->id, 'reverse:second', 'dispute');

    expect($reversed->status)->toBe(BillingTopup::STATUS_REVERSED)
        ->and($reversed->reversed)->toBeTrue()
        ->and($again->status)->toBe(BillingTopup::STATUS_REVERSED)
        ->and($ledger->walletSnapshot((string) $company->getKey())->balance)->toBe('0.000000000000')
        ->and(BillingTransaction::query()->where('kind', 'topup_credit')->count())->toBe(1)
        ->and(BillingTransaction::query()->where('kind', 'topup_reversal')->count())->toBe(1)
        ->and(BillingTransaction::query()->where('kind', 'topup_reversal')->value('amount'))->toBe('-100.000000000000');
});

it('rejects a fee that does not match the frozen policy snapshot', function (): void {
    $company = $this->billingCompany();
    $base = $this->verifiedTopup($company, '100.00');
    $invalid = new VerifiedTopup(
        $base->companyId,
        $base->currency,
        $base->creditAmount,
        '5.490000000000',
        '105.490000000000',
        null,
        null,
        $base->creditMinor,
        549,
        10549,
        null,
        null,
        $base->feeBps,
        $base->feePolicyVersion,
        null,
        $base->taxStatus,
        $base->stripeCheckoutSessionId,
        $base->stripePaymentIntentId,
        null,
        false,
        $base->idempotencyKey,
        null,
        null,
    );

    expect($this->billingException(fn (): mixed => app(BillingLedger::class)->creditTopup($invalid))->errorCode)
        ->toBe('billing_topup_invalid');
});

it('rejects a currency other than euro', function (): void {
    $company = $this->billingCompany();
    $base = $this->verifiedTopup($company, '10.00');
    $invalid = new VerifiedTopup(
        $base->companyId,
        'USD',
        $base->creditAmount,
        $base->feeAmount,
        $base->subtotalAmount,
        null,
        null,
        $base->creditMinor,
        $base->feeMinor,
        $base->subtotalMinor,
        null,
        null,
        $base->feeBps,
        $base->feePolicyVersion,
        null,
        $base->taxStatus,
        $base->stripeCheckoutSessionId,
        $base->stripePaymentIntentId,
        null,
        false,
        $base->idempotencyKey,
        null,
        null,
    );

    expect($this->billingException(fn (): mixed => app(BillingLedger::class)->creditTopup($invalid))->errorCode)
        ->toBe('billing_invalid_currency');
});

it('persists a pre-submission pending topup without any stripe object id', function (): void {
    $company = $this->billingCompany();

    $topup = BillingTopup::query()->create(pendingTopupAttributes($company, BillingTopup::STATUS_PENDING, 'manual'));

    expect($topup->refresh()->stripe_checkout_session_id)->toBeNull()
        ->and($topup->stripe_payment_intent_id)->toBeNull()
        ->and($topup->isInFlight())->toBeTrue()
        ->and($topup->status)->toBe(BillingTopup::STATUS_PENDING);
});

it('supports the automatic and unresolved stripe paths without a bogus paid state', function (): void {
    foreach ([BillingTopup::STATUS_QUEUED, BillingTopup::STATUS_SUBMITTING, BillingTopup::STATUS_REQUIRES_ACTION, BillingTopup::STATUS_UNKNOWN, BillingTopup::STATUS_CANCELLED] as $status) {
        $company = $this->billingCompany();
        $topup = BillingTopup::query()->create(pendingTopupAttributes($company, $status, 'automatic'));

        expect($topup->refresh()->status)->toBe($status)
            ->and($topup->stripe_checkout_session_id)->toBeNull()
            ->and($topup->stripe_payment_intent_id)->toBeNull()
            ->and($topup->isInFlight())->toBe($status !== BillingTopup::STATUS_CANCELLED);
    }
});

it('requires a stripe object once a topup leaves the submission phase', function (): void {
    $company = $this->billingCompany();

    expect(fn (): BillingTopup => DB::transaction(fn (): BillingTopup => BillingTopup::query()->create(pendingTopupAttributes($company, BillingTopup::STATUS_PROCESSING, 'manual'))))
        ->toThrow(QueryException::class);

    expect(fn (): BillingTopup => DB::transaction(fn (): BillingTopup => BillingTopup::query()->create(pendingTopupAttributes($company, BillingTopup::STATUS_PAID, 'manual'))))
        ->toThrow(QueryException::class);
});

it('keeps queued and submitting states automatic only', function (): void {
    $company = $this->billingCompany();

    expect(fn (): BillingTopup => DB::transaction(fn (): BillingTopup => BillingTopup::query()->create(pendingTopupAttributes($company, BillingTopup::STATUS_QUEUED, 'manual'))))
        ->toThrow(QueryException::class);

    expect(fn (): BillingTopup => DB::transaction(fn (): BillingTopup => BillingTopup::query()->create(pendingTopupAttributes($company, BillingTopup::STATUS_SUBMITTING, 'manual'))))
        ->toThrow(QueryException::class);

    $queued = BillingTopup::query()->create(pendingTopupAttributes($company, BillingTopup::STATUS_QUEUED, 'automatic'));

    expect($queued->refresh()->status)->toBe(BillingTopup::STATUS_QUEUED);
});

it('keeps one in-flight automatic topup per company', function (): void {
    $company = $this->billingCompany();

    $first = BillingTopup::query()->create(pendingTopupAttributes($company, BillingTopup::STATUS_QUEUED, 'automatic'));

    expect(fn (): BillingTopup => DB::transaction(fn (): BillingTopup => BillingTopup::query()->create(pendingTopupAttributes($company, BillingTopup::STATUS_PENDING, 'automatic'))))
        ->toThrow(QueryException::class);

    $first->forceFill([
        'status' => BillingTopup::STATUS_PAID,
        'stripe_payment_intent_id' => 'pi_one_'.(string) Str::ulid(),
        'credited_at' => now(),
    ])->save();

    $second = BillingTopup::query()->create(pendingTopupAttributes($company, BillingTopup::STATUS_PENDING, 'automatic'));

    expect($second->exists)->toBeTrue()
        ->and(BillingTopup::query()->where('company_id', $company->getKey())->count())->toBe(2);
});

it('allows an in-flight automatic topup for a different company', function (): void {
    $companyOne = $this->billingCompany();
    $companyTwo = $this->billingCompany();

    $first = BillingTopup::query()->create(pendingTopupAttributes($companyOne, BillingTopup::STATUS_SUBMITTING, 'automatic'));
    $second = BillingTopup::query()->create(pendingTopupAttributes($companyTwo, BillingTopup::STATUS_SUBMITTING, 'automatic'));

    expect($first->exists)->toBeTrue()
        ->and($second->exists)->toBeTrue();
});

function pendingTopupAttributes(Company $company, string $status, string $fundingSource): array
{
    return [
        'company_id' => (string) $company->getKey(),
        'currency' => 'EUR',
        'credit_amount' => '10.000000000000',
        'fee_amount' => '0.550000000000',
        'subtotal_amount' => '10.550000000000',
        'credit_minor' => 1000,
        'fee_minor' => 55,
        'subtotal_minor' => 1055,
        'fee_policy_version' => '2026-10-30',
        'status' => $status,
        'funding_source' => $fundingSource,
        'idempotency_key' => $fundingSource.':'.(string) Str::ulid(),
    ];
}
