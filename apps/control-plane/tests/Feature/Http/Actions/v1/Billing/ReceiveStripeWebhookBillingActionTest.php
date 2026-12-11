<?php

declare(strict_types=1);

use App\Models\BillingAutoRechargeSetting;
use App\Models\BillingTopup;
use App\Models\BillingTransaction;
use App\Models\BillingWallet;
use App\Models\BillingWebhookReceipt;
use App\Services\Billing\BillingLedger;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Schema;
use Illuminate\Support\Str;
use Tests\Support\BillingFixtures;
use Tests\Support\StripePaymentsFixtures;

uses(BillingFixtures::class, StripePaymentsFixtures::class);

beforeEach(function (): void {
    $this->enablePayments();
});

it('credits once from a signed paid checkout and stores inbox metadata only', function (): void {
    $company = $this->billingCompany();
    $this->walletWithCustomer($company);
    $topup = $this->pendingTopup($company);
    $session = $this->checkoutSession($company, $topup);
    Http::fake(['api.stripe.com/v1/checkout/sessions/*' => Http::response($session, 200)]);

    [$payload, $signature] = $this->signedWebhook('checkout.session.completed', [
        'id' => $session['id'],
        'object' => 'checkout.session',
        'livemode' => false,
    ]);

    $response = $this->postStripeWebhook($payload, $signature);

    $response->assertOk()
        ->assertJsonPath('status', 'ok')
        ->assertJsonMissingPath('payload')
        ->assertJsonMissingPath('data');

    $topup->refresh();
    $receipt = BillingWebhookReceipt::query()->sole();

    expect($topup->status)->toBe(BillingTopup::STATUS_PAID)
        ->and($topup->credited_at)->not->toBeNull()
        ->and($topup->tax_amount)->toBe('0.000000000000')
        ->and($topup->total_amount)->toBe('105.500000000000')
        ->and($topup->stripe_payment_intent_id)->toBe((string) $session['payment_intent'])
        ->and(BillingWallet::query()->sole()->balance_amount)->toBe('100.000000000000')
        ->and(BillingTransaction::query()->where('kind', 'topup_credit')->count())->toBe(1)
        ->and($receipt->state)->toBe('processed')
        ->and($receipt->company_id)->toBe((string) $company->getKey())
        ->and($receipt->topup_id)->toBe((string) $topup->getKey())
        ->and(strlen((string) $receipt->payload_hash))->toBe(64)
        ->and(Schema::hasColumn('billing_webhook_receipts', 'payload'))->toBeFalse();

    Http::assertSentCount(1);
});

it('does not duplicate credit for a repeated event or an out-of-order payment intent', function (): void {
    $company = $this->billingCompany();
    $this->walletWithCustomer($company);
    $topup = $this->pendingTopup($company);
    $session = $this->checkoutSession($company, $topup);
    $intent = $this->paymentIntent($company, $topup, [
        'id' => (string) $session['payment_intent'],
        'amount' => 10550,
        'amount_received' => 10550,
    ]);
    Http::fake([
        'api.stripe.com/v1/checkout/sessions/*' => Http::response($session, 200),
        'api.stripe.com/v1/payment_intents/*' => Http::response($intent, 200),
    ]);

    [$payload, $signature] = $this->signedWebhook('payment_intent.succeeded', [
        'id' => $intent['id'],
        'object' => 'payment_intent',
        'livemode' => false,
    ]);
    $this->postStripeWebhook($payload, $signature)->assertOk();

    [$checkoutPayload, $checkoutSignature] = $this->signedWebhook('checkout.session.completed', [
        'id' => $session['id'],
        'object' => 'checkout.session',
        'livemode' => false,
    ]);
    $this->postStripeWebhook($checkoutPayload, $checkoutSignature)->assertOk();
    $this->postStripeWebhook($checkoutPayload, $checkoutSignature)->assertOk();

    expect(BillingWallet::query()->sole()->balance_amount)->toBe('100.000000000000')
        ->and(BillingTransaction::query()->where('kind', 'topup_credit')->count())->toBe(1)
        ->and(BillingWebhookReceipt::query()->count())->toBe(2);
});

it('rejects cross-company payment metadata without crediting', function (): void {
    $company = $this->billingCompany();
    $other = $this->billingCompany();
    $this->walletWithCustomer($company);
    $topup = $this->pendingTopup($company);
    $session = $this->checkoutSession($company, $topup, [
        'metadata' => [
            'company_id' => (string) $other->getKey(),
            'topup_id' => (string) $topup->getKey(),
        ],
    ]);
    Http::fake(['api.stripe.com/v1/checkout/sessions/*' => Http::response($session, 200)]);

    [$payload, $signature] = $this->signedWebhook('checkout.session.completed', [
        'id' => $session['id'],
        'object' => 'checkout.session',
        'livemode' => false,
    ]);
    $this->postStripeWebhook($payload, $signature)->assertOk();

    expect($topup->refresh()->status)->toBe(BillingTopup::STATUS_PENDING)
        ->and($topup->credited_at)->toBeNull()
        ->and(BillingWallet::query()->where('company_id', $company->getKey())->sole()->balance_amount)->toBe('0.000000000000')
        ->and(BillingWebhookReceipt::query()->where('last_error_code', 'billing_topup_conflict')->exists())->toBeTrue();
});

it('rejects a bad signature, an oversized body, and a replayed event with a different payload', function (): void {
    Http::fake();

    $this->postStripeWebhook('{"id":"evt_bad"}', 't=1,v1=bad')->assertStatus(400);
    expect(BillingWebhookReceipt::query()->count())->toBe(0);

    config()->set('billing_payments.stripe.webhook_body_limit_bytes', 10);
    $this->postStripeWebhook(str_repeat('x', 20), 't=1,v1=bad')->assertStatus(413);
    expect(BillingWebhookReceipt::query()->count())->toBe(0);

    config()->set('billing_payments.stripe.webhook_body_limit_bytes', 1048576);
    [$first, $firstSignature] = $this->signedWebhook('customer.created', [
        'id' => 'cus_replay',
        'object' => 'customer',
        'livemode' => false,
    ], 'evt_replay');
    $this->postStripeWebhook($first, $firstSignature)->assertOk();

    [$second, $secondSignature] = $this->signedWebhook('customer.updated', [
        'id' => 'cus_replay',
        'object' => 'customer',
        'livemode' => false,
    ], 'evt_replay');
    $this->postStripeWebhook($second, $secondSignature)
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_webhook_replay_conflict');
});

it('never credits unpaid, no-payment-required, or sca-pending checkouts', function (): void {
    $company = $this->billingCompany();
    $this->walletWithCustomer($company);
    $stub = $this->fakeStripeObjectFetches();

    $unpaid = $this->pendingTopup($company, ['stripe_checkout_session_id' => 'cs_test_unpaid']);
    $unpaidSession = $this->checkoutSession($company, $unpaid, [
        'id' => 'cs_test_unpaid',
        'payment_status' => 'unpaid',
        'amount_total' => 10550,
    ]);
    $stub($unpaidSession);
    [$payload, $signature] = $this->signedWebhook('checkout.session.completed', [
        'id' => 'cs_test_unpaid',
        'object' => 'checkout.session',
        'livemode' => false,
    ]);
    $this->postStripeWebhook($payload, $signature)->assertOk();

    expect($unpaid->refresh()->status)->toBe(BillingTopup::STATUS_PROCESSING)
        ->and($unpaid->credited_at)->toBeNull()
        ->and(BillingWallet::query()->sole()->balance_amount)->toBe('0.000000000000');

    $free = $this->pendingTopup($company, ['stripe_checkout_session_id' => 'cs_test_free']);
    $freeSession = $this->checkoutSession($company, $free, [
        'id' => 'cs_test_free',
        'payment_status' => 'no_payment_required',
        'amount_total' => 0,
        'amount_subtotal' => 0,
        'total_details' => ['amount_tax' => 0],
    ]);
    $stub($freeSession);
    [$freePayload, $freeSignature] = $this->signedWebhook('checkout.session.completed', [
        'id' => 'cs_test_free',
        'object' => 'checkout.session',
        'livemode' => false,
    ]);
    $this->postStripeWebhook($freePayload, $freeSignature)->assertOk();

    expect($free->refresh()->status)->toBe(BillingTopup::STATUS_CANCELLED)
        ->and($free->credited_at)->toBeNull()
        ->and(BillingWebhookReceipt::query()->where('last_error_code', 'billing_payment_not_required')->exists())->toBeTrue();

    $sca = $this->pendingTopup($company, ['stripe_payment_intent_id' => 'pi_test_sca']);
    $scaIntent = $this->paymentIntent($company, $sca, [
        'id' => 'pi_test_sca',
        'status' => 'requires_action',
        'amount' => 10550,
        'amount_received' => 0,
        'total_details' => ['amount_tax' => 0],
    ]);
    $stub($scaIntent);
    [$scaPayload, $scaSignature] = $this->signedWebhook('payment_intent.requires_action', [
        'id' => 'pi_test_sca',
        'object' => 'payment_intent',
        'livemode' => false,
    ]);
    $this->postStripeWebhook($scaPayload, $scaSignature)->assertOk();

    expect($sca->refresh()->status)->toBe(BillingTopup::STATUS_REQUIRES_ACTION)
        ->and($sca->credited_at)->toBeNull()
        ->and(BillingWallet::query()->sole()->balance_amount)->toBe('0.000000000000');
});

it('credits an asynchronous checkout only after the paid async success', function (): void {
    $company = $this->billingCompany();
    $this->walletWithCustomer($company);
    $topup = $this->pendingTopup($company, ['stripe_checkout_session_id' => 'cs_test_async']);
    $stub = $this->fakeStripeObjectFetches();
    $unpaid = $this->checkoutSession($company, $topup, [
        'id' => 'cs_test_async',
        'payment_status' => 'unpaid',
        'amount_total' => 10550,
    ]);
    $stub($unpaid);

    [$payload, $signature] = $this->signedWebhook('checkout.session.completed', [
        'id' => 'cs_test_async',
        'object' => 'checkout.session',
        'livemode' => false,
    ]);
    $this->postStripeWebhook($payload, $signature)->assertOk();

    expect($topup->refresh()->status)->toBe(BillingTopup::STATUS_PROCESSING)
        ->and($topup->credited_at)->toBeNull()
        ->and(BillingWallet::query()->sole()->balance_amount)->toBe('0.000000000000');

    $paid = $this->checkoutSession($company, $topup, [
        'id' => 'cs_test_async',
        'payment_status' => 'paid',
        'amount_total' => 10550,
    ]);
    $stub($paid);

    [$asyncPayload, $asyncSignature] = $this->signedWebhook('checkout.session.async_payment_succeeded', [
        'id' => 'cs_test_async',
        'object' => 'checkout.session',
        'livemode' => false,
    ]);
    $this->postStripeWebhook($asyncPayload, $asyncSignature)->assertOk();

    expect($topup->refresh()->status)->toBe(BillingTopup::STATUS_PAID)
        ->and(BillingWallet::query()->sole()->balance_amount)->toBe('100.000000000000')
        ->and(BillingTransaction::query()->where('kind', 'topup_credit')->count())->toBe(1);
});

it('keeps a failed payment recoverable and credits a late success once', function (): void {
    $company = $this->billingCompany();
    $this->walletWithCustomer($company);
    $topup = $this->pendingTopup($company, ['stripe_payment_intent_id' => 'pi_test_late']);
    $failed = $this->paymentIntent($company, $topup, [
        'id' => 'pi_test_late',
        'status' => 'requires_payment_method',
        'amount' => 10550,
        'amount_received' => 0,
        'total_details' => ['amount_tax' => 0],
    ]);
    $paid = $this->paymentIntent($company, $topup, [
        'id' => 'pi_test_late',
        'status' => 'succeeded',
        'amount' => 10550,
        'amount_received' => 10550,
        'total_details' => ['amount_tax' => 0],
    ]);
    Http::fakeSequence('api.stripe.com/v1/payment_intents/*')
        ->push($failed, 200)
        ->push($paid, 200);

    [$failedPayload, $failedSignature] = $this->signedWebhook('payment_intent.payment_failed', [
        'id' => 'pi_test_late',
        'object' => 'payment_intent',
        'livemode' => false,
    ]);
    $this->postStripeWebhook($failedPayload, $failedSignature)->assertOk();

    expect($topup->refresh()->status)->toBe(BillingTopup::STATUS_UNKNOWN)
        ->and($topup->credited_at)->toBeNull();

    [$paidPayload, $paidSignature] = $this->signedWebhook('payment_intent.succeeded', [
        'id' => 'pi_test_late',
        'object' => 'payment_intent',
        'livemode' => false,
    ]);
    $this->postStripeWebhook($paidPayload, $paidSignature)->assertOk();

    expect($topup->refresh()->status)->toBe(BillingTopup::STATUS_PAID)
        ->and(BillingWallet::query()->sole()->balance_amount)->toBe('100.000000000000')
        ->and(BillingTransaction::query()->where('kind', 'topup_credit')->count())->toBe(1);
});

it('credits a late paid automatic top-up after the option is disabled', function (): void {
    $company = $this->billingCompany();
    $this->walletWithCustomer($company);
    $setting = BillingAutoRechargeSetting::query()->create([
        'id' => 'bar_'.(string) Str::ulid(),
        'company_id' => (string) $company->getKey(),
        'enabled' => false,
        'amount' => '10.000000000000',
        'threshold' => '5.000000000000',
        'state' => BillingAutoRechargeSetting::STATE_DISABLED,
        'armed' => false,
        'config_version' => 2,
        'consent_version' => 'consent',
        'consent_at' => now(),
    ]);
    $topup = $this->pendingTopup($company, [
        'funding_source' => 'automatic',
        'auto_recharge_setting_id' => $setting->getKey(),
        'stripe_payment_intent_id' => 'pi_test_auto_late',
    ]);
    $paid = $this->paymentIntent($company, $topup, [
        'id' => 'pi_test_auto_late',
        'status' => 'succeeded',
        'amount' => 10550,
        'amount_received' => 10550,
        'total_details' => ['amount_tax' => 0],
    ]);
    Http::fake(['api.stripe.com/v1/payment_intents/*' => Http::response($paid, 200)]);

    [$payload, $signature] = $this->signedWebhook('payment_intent.succeeded', [
        'id' => 'pi_test_auto_late',
        'object' => 'payment_intent',
        'livemode' => false,
    ]);
    $this->postStripeWebhook($payload, $signature)->assertOk();

    expect($topup->refresh()->status)->toBe(BillingTopup::STATUS_PAID)
        ->and(BillingWallet::query()->sole()->balance_amount)->toBe('100.000000000000')
        ->and($setting->refresh()->enabled)->toBeFalse()
        ->and($setting->state)->toBe(BillingAutoRechargeSetting::STATE_DISABLED)
        ->and(BillingTransaction::query()->where('kind', 'topup_credit')->count())->toBe(1);
});

it('applies a compensating reversal for a full refund and leaves a partial refund for manual reconciliation', function (): void {
    $company = $this->billingCompany();
    $this->walletWithCustomer($company);
    $topup = $this->pendingTopup($company, [
        'stripe_payment_intent_id' => 'pi_test_refund',
        'tax_amount' => '0.000000000000',
        'tax_minor' => 0,
        'total_amount' => '105.500000000000',
        'total_minor' => 10550,
    ]);
    app(BillingLedger::class)->creditTopup($this->verifiedFromLocal($topup));
    $charge = [
        'id' => 'ch_test_refund',
        'object' => 'charge',
        'payment_intent' => 'pi_test_refund',
        'amount' => 10550,
        'amount_refunded' => 10550,
        'refunded' => true,
        'currency' => 'eur',
        'livemode' => false,
    ];
    $stub = $this->fakeStripeObjectFetches();
    $stub($charge);
    [$payload, $signature] = $this->signedWebhook('charge.refunded', [
        'id' => 'ch_test_refund',
        'object' => 'charge',
        'livemode' => false,
    ]);
    $this->postStripeWebhook($payload, $signature)->assertOk();

    expect($topup->refresh()->status)->toBe(BillingTopup::STATUS_REVERSED)
        ->and(BillingWallet::query()->sole()->balance_amount)->toBe('0.000000000000')
        ->and(BillingTransaction::query()->where('kind', 'topup_reversal')->count())->toBe(1);

    $partialCompany = $this->billingCompany();
    $this->walletWithCustomer($partialCompany);
    $partial = $this->pendingTopup($partialCompany, [
        'stripe_payment_intent_id' => 'pi_test_partial',
        'tax_amount' => '0.000000000000',
        'tax_minor' => 0,
        'total_amount' => '105.500000000000',
        'total_minor' => 10550,
    ]);
    app(BillingLedger::class)->creditTopup($this->verifiedFromLocal($partial));
    $partialCharge = array_replace($charge, [
        'id' => 'ch_test_partial',
        'payment_intent' => 'pi_test_partial',
        'amount_refunded' => 1000,
        'refunded' => false,
    ]);
    $stub($partialCharge);
    [$partialPayload, $partialSignature] = $this->signedWebhook('charge.refunded', [
        'id' => 'ch_test_partial',
        'object' => 'charge',
        'livemode' => false,
    ]);
    $this->postStripeWebhook($partialPayload, $partialSignature)->assertOk();

    expect($partial->refresh()->status)->toBe(BillingTopup::STATUS_PAID)
        ->and(BillingTransaction::query()->where('company_id', $partialCompany->getKey())->where('kind', 'topup_reversal')->count())->toBe(0)
        ->and(BillingWallet::query()->where('company_id', $partialCompany->getKey())->sole()->balance_amount)->toBe('100.000000000000')
        ->and(BillingWallet::query()->where('company_id', $partialCompany->getKey())->sole()->financial_state)->toBe('review_required')
        ->and(BillingWallet::query()->where('company_id', $partialCompany->getKey())->sole()->financial_review_reason)->toBe('refund_partial')
        ->and(BillingWebhookReceipt::query()->where('topup_id', $partial->getKey())->sole()->state)->toBe('processed');

    [$project, $apiKey, $workspace] = $this->billingProject($partialCompany);
    $turnId = 'turn_'.(string) Str::ulid();
    $invocation = $this->billingInvocation($project, $apiKey, $workspace, $turnId);
    $context = $this->billingContext($partialCompany, $project, $apiKey, $workspace, $turnId);
    $source = $this->billingSource($invocation);
    $ledger = app(BillingLedger::class);

    expect($this->billingException(fn (): mixed => $ledger->reserve($context, $source, '1.00'))->errorCode)
        ->toBe('billing_financial_review_required')
        ->and($ledger->checkAdmission($context, $source, '1.00')->reason)->toBe('billing_financial_review_required');
});

it('puts a partial dispute into financial review without zeroing credited history', function (): void {
    $company = $this->billingCompany();
    $this->walletWithCustomer($company);
    $topup = $this->pendingTopup($company, [
        'stripe_payment_intent_id' => 'pi_test_dispute_partial',
        'tax_amount' => '0.000000000000',
        'tax_minor' => 0,
        'total_amount' => '105.500000000000',
        'total_minor' => 10550,
    ]);
    app(BillingLedger::class)->creditTopup($this->verifiedFromLocal($topup));
    $dispute = [
        'id' => 'dp_test_partial',
        'object' => 'dispute',
        'status' => 'lost',
        'amount' => 1000,
        'currency' => 'eur',
        'charge' => 'ch_test_dispute_partial',
        'livemode' => false,
    ];
    $charge = [
        'id' => 'ch_test_dispute_partial',
        'object' => 'charge',
        'payment_intent' => 'pi_test_dispute_partial',
        'amount' => 10550,
        'amount_refunded' => 0,
        'refunded' => false,
        'currency' => 'eur',
        'livemode' => false,
    ];
    Http::fake([
        'api.stripe.com/v1/disputes/*' => Http::response($dispute, 200),
        'api.stripe.com/v1/charges/*' => Http::response($charge, 200),
    ]);
    [$payload, $signature] = $this->signedWebhook('charge.dispute.closed', [
        'id' => 'dp_test_partial',
        'object' => 'dispute',
        'livemode' => false,
    ]);
    $this->postStripeWebhook($payload, $signature)->assertOk();

    expect($topup->refresh()->status)->toBe(BillingTopup::STATUS_PAID)
        ->and(BillingWallet::query()->sole()->balance_amount)->toBe('100.000000000000')
        ->and(BillingWallet::query()->sole()->financial_state)->toBe('review_required')
        ->and(BillingWallet::query()->sole()->financial_review_reason)->toBe('dispute_partial')
        ->and(BillingTransaction::query()->where('kind', 'topup_reversal')->count())->toBe(0);
});

it('saves a setup payment method without crediting the wallet', function (): void {
    $company = $this->billingCompany();
    $wallet = $this->walletWithCustomer($company);
    $session = $this->setupCheckoutSession($company);
    $intent = $this->setupIntent([
        'id' => (string) $session['setup_intent'],
        'customer' => $wallet->stripe_customer_id,
        'payment_method' => 'pm_test_saved',
    ]);
    Http::fake([
        'api.stripe.com/v1/checkout/sessions/*' => Http::response($session, 200),
        'api.stripe.com/v1/setup_intents/*' => Http::response($intent, 200),
    ]);

    [$payload, $signature] = $this->signedWebhook('checkout.session.completed', [
        'id' => $session['id'],
        'object' => 'checkout.session',
        'livemode' => false,
    ]);
    $this->postStripeWebhook($payload, $signature)->assertOk();

    expect($wallet->refresh()->stripe_payment_method_id)->toBe('pm_test_saved')
        ->and($wallet->payment_method_configured_at)->not->toBeNull()
        ->and(BillingWallet::query()->sole()->balance_amount)->toBe('0.000000000000')
        ->and(BillingTransaction::query()->count())->toBe(0);
});
