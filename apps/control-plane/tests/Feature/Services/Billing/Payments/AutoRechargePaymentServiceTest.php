<?php

declare(strict_types=1);

use App\Models\BillingAutoRechargeSetting;
use App\Models\BillingTopup;
use App\Models\BillingTransaction;
use App\Models\BillingWallet;
use App\Models\Company;
use App\Services\Billing\Payments\AutoRechargePaymentService;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Str;
use Tests\Support\BillingFixtures;
use Tests\Support\StripePaymentsFixtures;

uses(BillingFixtures::class, StripePaymentsFixtures::class);

beforeEach(function (): void {
    $this->enablePayments();
});

afterEach(function (): void {
    BillingTopup::flushEventListeners();
});

function automaticSetting(Company $company, array $overrides = []): BillingAutoRechargeSetting
{
    return BillingAutoRechargeSetting::query()->create(array_replace([
        'id' => 'bar_'.(string) Str::ulid(),
        'company_id' => (string) $company->getKey(),
        'enabled' => true,
        'amount' => '10.000000000000',
        'threshold' => '5.000000000000',
        'state' => BillingAutoRechargeSetting::STATE_ARMED,
        'armed' => true,
        'episode_id' => 'arep_'.(string) Str::ulid(),
        'episode_opened_at' => now(),
        'episode_closed_at' => null,
        'config_version' => 1,
        'consent_version' => 'consent',
        'consent_at' => now(),
    ], $overrides));
}

it('charges one automatic top-up, credits the nominal amount, and never chains', function (): void {
    $company = $this->billingCompany();
    $this->walletWithCustomer($company, true);
    automaticSetting($company);

    Http::fake(function ($request) use ($company) {
        if (str_ends_with($request->url(), '/v1/tax/calculations')) {
            return Http::response([
                'id' => 'taxcalc_auto',
                'amount_total' => 1110,
                'tax_amount_exclusive' => 55,
                'currency' => 'eur',
                'taxability_reason' => 'standard_rated',
            ], 200);
        }

        if (str_ends_with($request->url(), '/v1/payment_intents')) {
            $topupId = data_get($request->data(), 'metadata.topup_id');
            $topup = BillingTopup::query()->whereKey($topupId)->firstOrFail();

            return Http::response($this->paymentIntent($company, $topup, [
                'id' => 'pi_auto_success',
                'amount' => 1110,
                'amount_received' => 1110,
                'total_details' => ['amount_tax' => 55],
            ]), 200);
        }

        $topup = BillingTopup::query()->where('stripe_payment_intent_id', 'pi_auto_success')->firstOrFail();

        return Http::response($this->paymentIntent($company, $topup, [
            'id' => 'pi_auto_success',
            'amount' => 1110,
            'amount_received' => 1110,
            'total_details' => ['amount_tax' => 55],
        ]), 200);
    });

    $result = app(AutoRechargePaymentService::class)->attempt((string) $company->getKey());

    expect($result)->not->toBeNull()
        ->and($result->creditAmount)->toBe('10.000000000000')
        ->and(BillingWallet::query()->sole()->balance_amount)->toBe('10.000000000000')
        ->and(BillingTopup::query()->sole()->status)->toBe(BillingTopup::STATUS_PAID)
        ->and(BillingTopup::query()->sole()->funding_source)->toBe('automatic')
        ->and(BillingTransaction::query()->where('kind', 'topup_credit')->count())->toBe(1)
        ->and(BillingAutoRechargeSetting::query()->sole()->state)->toBe(BillingAutoRechargeSetting::STATE_IDLE)
        ->and(BillingAutoRechargeSetting::query()->sole()->armed)->toBeFalse();

    $topup = BillingTopup::query()->sole();

    Http::assertSent(function ($request) use ($topup): bool {
        parse_str($request->body(), $form);

        return str_ends_with($request->url(), '/v1/tax/calculations')
            && $request->method() === 'POST'
            && $request->hasHeader('Content-Type', 'application/x-www-form-urlencoded')
            && $request->hasHeader('Stripe-Version', (string) config('billing_payments.stripe.api_version'))
            && $request->hasHeader('Idempotency-Key', 'billing_auto_tax:'.$topup->getKey())
            && ($form['line_items'][0]['amount'] ?? null) === '1055'
            && ($form['line_items'][0]['tax_code'] ?? null) === 'txcd_test_credit';
    });

    Http::assertSent(function ($request) use ($topup): bool {
        parse_str($request->body(), $form);

        return str_ends_with($request->url(), '/v1/payment_intents')
            && $request->method() === 'POST'
            && $request->hasHeader('Content-Type', 'application/x-www-form-urlencoded')
            && $request->hasHeader('Stripe-Version', (string) config('billing_payments.stripe.api_version'))
            && $request->hasHeader('Idempotency-Key', 'billing_auto_pi:'.$topup->getKey())
            && ($form['amount'] ?? null) === '1110'
            && ($form['hooks']['inputs']['tax']['calculation'] ?? null) === 'taxcalc_auto'
            && ($form['payment_method_options']['card']['request_three_d_secure'] ?? null) === null
            && ($form['off_session'] ?? null) === 'true'
            && ($form['confirm'] ?? null) === 'true'
            && ($form['metadata']['topup_id'] ?? null) === (string) $topup->getKey();
    });

    expect($topup->tax_calculation_ref)->toBe('taxcalc_auto')
        ->and($topup->auto_recharge_config_version)->toBe(1)
        ->and($topup->auto_recharge_threshold)->toBe('5.000000000000');

    $sent = Http::recorded()->count();
    expect(app(AutoRechargePaymentService::class)->attempt((string) $company->getKey()))->toBeNull()
        ->and(Http::recorded()->count())->toBe($sent)
        ->and(BillingTopup::query()->count())->toBe(1);
});

it('resumes one queued attempt instead of creating a second pending top-up', function (): void {
    $company = $this->billingCompany();
    $this->walletWithCustomer($company, true);
    $setting = automaticSetting($company);
    $queuedId = 'btop_'.(string) Str::ulid();
    $queued = $this->pendingTopup($company, [
        'id' => $queuedId,
        'status' => BillingTopup::STATUS_QUEUED,
        'funding_source' => 'automatic',
        'auto_recharge_setting_id' => $setting->getKey(),
        'auto_recharge_config_version' => $setting->config_version,
        'auto_recharge_episode_id' => $setting->episode_id,
        'auto_recharge_threshold' => '5.000000000000',
        'consent_version' => 'consent',
        'credit_amount' => '10.000000000000',
        'fee_amount' => '0.550000000000',
        'subtotal_amount' => '10.550000000000',
        'credit_minor' => 1000,
        'fee_minor' => 55,
        'subtotal_minor' => 1055,
        'idempotency_key' => 'automatic_topup:'.$queuedId,
    ]);

    Http::fake(function ($request) use ($company) {
        if (str_ends_with($request->url(), '/v1/tax/calculations')) {
            return Http::response(['id' => 'taxcalc_resume', 'amount_total' => 1055, 'tax_amount_exclusive' => 0, 'currency' => 'eur'], 200);
        }

        if (str_ends_with($request->url(), '/v1/payment_intents')) {
            $topup = BillingTopup::query()->where('status', 'processing')->first()
                ?? BillingTopup::query()->sole();

            return Http::response($this->paymentIntent($company, $topup, [
                'id' => 'pi_auto_resume',
                'amount' => 1055,
                'amount_received' => 1055,
                'total_details' => ['amount_tax' => 0],
            ]), 200);
        }

        $topup = BillingTopup::query()->where('stripe_payment_intent_id', 'pi_auto_resume')->firstOrFail();

        return Http::response($this->paymentIntent($company, $topup, [
            'id' => 'pi_auto_resume',
            'amount' => 1055,
            'amount_received' => 1055,
            'total_details' => ['amount_tax' => 0],
        ]), 200);
    });

    app(AutoRechargePaymentService::class)->attempt((string) $company->getKey());

    expect(BillingTopup::query()->count())->toBe(1)
        ->and(BillingTopup::query()->sole()->getKey())->toBe($queued->getKey())
        ->and(BillingTopup::query()->sole()->status)->toBe(BillingTopup::STATUS_PAID)
        ->and(BillingWallet::query()->sole()->balance_amount)->toBe('10.000000000000');
});

it('does not create a second payment intent while an unknown attempt is in flight', function (): void {
    $company = $this->billingCompany();
    $this->walletWithCustomer($company, true);
    automaticSetting($company, [
        'state' => BillingAutoRechargeSetting::STATE_UNKNOWN,
        'armed' => false,
    ]);
    $unknown = $this->pendingTopup($company, [
        'status' => BillingTopup::STATUS_UNKNOWN,
        'funding_source' => 'automatic',
        'stripe_payment_intent_id' => 'pi_auto_unknown',
        'idempotency_key' => 'automatic_topup:'.(string) Str::ulid(),
    ]);
    Http::fake();

    expect(app(AutoRechargePaymentService::class)->attempt((string) $company->getKey()))->toBeNull()
        ->and(BillingTopup::query()->count())->toBe(1)
        ->and($unknown->refresh()->status)->toBe(BillingTopup::STATUS_UNKNOWN);

    Http::assertNothingSent();
});

it('stops after a declined payment and never sends a fresh intent', function (): void {
    $company = $this->billingCompany();
    $this->walletWithCustomer($company, true);
    automaticSetting($company);
    $creates = 0;

    Http::fake(function ($request) use ($company, &$creates) {
        if (str_ends_with($request->url(), '/v1/tax/calculations')) {
            return Http::response(['id' => 'taxcalc_declined', 'amount_total' => 1055, 'tax_amount_exclusive' => 0, 'currency' => 'eur'], 200);
        }

        if (str_ends_with($request->url(), '/v1/payment_intents')) {
            $creates++;
            $topupId = data_get($request->data(), 'metadata.topup_id');
            $topup = BillingTopup::query()->whereKey($topupId)->firstOrFail();

            return Http::response($this->paymentIntent($company, $topup, [
                'id' => 'pi_auto_declined',
                'status' => 'requires_payment_method',
                'amount' => 1055,
                'amount_received' => 0,
                'total_details' => ['amount_tax' => 0],
            ]), 200);
        }

        return Http::response([], 500);
    });

    expect(app(AutoRechargePaymentService::class)->attempt((string) $company->getKey()))->toBeNull()
        ->and(BillingTopup::query()->sole()->status)->toBe(BillingTopup::STATUS_UNKNOWN)
        ->and(BillingWallet::query()->sole()->balance_amount)->toBe('0.000000000000')
        ->and(BillingAutoRechargeSetting::query()->sole()->state)->toBe(BillingAutoRechargeSetting::STATE_UNKNOWN);

    app(AutoRechargePaymentService::class)->attempt((string) $company->getKey());

    expect($creates)->toBe(1)
        ->and(BillingTopup::query()->count())->toBe(1)
        ->and(BillingTransaction::query()->count())->toBe(0);
});

it('does not charge when tax calculation, payment method, or the toggle is missing', function (): void {
    $company = $this->billingCompany();
    $this->walletWithCustomer($company, true);
    automaticSetting($company);
    Http::fake(['api.stripe.com/v1/tax/calculations' => Http::response(['error' => ['code' => 'server_error']], 500)]);

    expect(app(AutoRechargePaymentService::class)->attempt((string) $company->getKey()))->toBeNull();

    expect(BillingTopup::query()->sole()->status)->toBe(BillingTopup::STATUS_CANCELLED)
        ->and(BillingAutoRechargeSetting::query()->sole()->state)->toBe(BillingAutoRechargeSetting::STATE_IDLE)
        ->and(BillingTransaction::query()->count())->toBe(0);

    $noMethodCompany = $this->billingCompany();
    $this->walletWithCustomer($noMethodCompany);
    automaticSetting($noMethodCompany);
    Http::fake();

    expect(app(AutoRechargePaymentService::class)->attempt((string) $noMethodCompany->getKey()))->toBeNull()
        ->and(BillingTopup::query()->where('company_id', $noMethodCompany->getKey())->count())->toBe(0)
        ->and(BillingAutoRechargeSetting::query()->where('company_id', $noMethodCompany->getKey())->sole()->state)->toBe(BillingAutoRechargeSetting::STATE_IDLE);

    $disabledCompany = $this->billingCompany();
    $this->walletWithCustomer($disabledCompany, true);
    automaticSetting($disabledCompany, ['enabled' => false, 'state' => BillingAutoRechargeSetting::STATE_DISABLED, 'armed' => false]);
    Http::fake();

    expect(app(AutoRechargePaymentService::class)->attempt((string) $disabledCompany->getKey()))->toBeNull();
    Http::assertNothingSent();
});

it('does not send a payment intent when the toggle is disabled after tax persistence', function (): void {
    $company = $this->billingCompany();
    $this->walletWithCustomer($company, true);
    $setting = automaticSetting($company);
    $disabled = false;

    BillingTopup::updated(function (BillingTopup $topup) use ($company, &$disabled, $setting): void {
        if ($disabled || ! $topup->wasChanged('tax_minor') || $topup->tax_minor === null) {
            return;
        }

        $disabled = true;
        BillingAutoRechargeSetting::query()
            ->where('company_id', (string) $company->getKey())
            ->update([
                'enabled' => false,
                'state' => BillingAutoRechargeSetting::STATE_DISABLED,
                'armed' => false,
                'config_version' => $setting->config_version + 1,
            ]);
    });

    Http::fake(function ($request) {
        if (str_ends_with($request->url(), '/v1/tax/calculations')) {
            return Http::response([
                'id' => 'taxcalc_barrier',
                'amount_total' => 1055,
                'tax_amount_exclusive' => 0,
                'currency' => 'eur',
            ], 200);
        }

        return Http::response(['error' => ['code' => 'should_not_charge']], 500);
    });

    expect(app(AutoRechargePaymentService::class)->attempt((string) $company->getKey()))->toBeNull()
        ->and($disabled)->toBeTrue()
        ->and(BillingTopup::query()->sole()->status)->toBe(BillingTopup::STATUS_CANCELLED)
        ->and(BillingTopup::query()->sole()->stripe_payment_intent_id)->toBeNull()
        ->and(BillingWallet::query()->sole()->balance_amount)->toBe('0.000000000000')
        ->and(BillingAutoRechargeSetting::query()->sole()->state)->toBe(BillingAutoRechargeSetting::STATE_DISABLED);

    Http::assertSent(fn ($request): bool => str_ends_with($request->url(), '/v1/tax/calculations'));
    Http::assertNotSent(fn ($request): bool => str_ends_with($request->url(), '/v1/payment_intents'));
});

it('credits a submitted automatic payment once when the toggle is disabled during submission', function (): void {
    $company = $this->billingCompany();
    $this->walletWithCustomer($company, true);
    $setting = automaticSetting($company);

    Http::fake(function ($request) use ($company, $setting) {
        if (str_ends_with($request->url(), '/v1/tax/calculations')) {
            return Http::response([
                'id' => 'taxcalc_submitted',
                'amount_total' => 1055,
                'tax_amount_exclusive' => 0,
                'currency' => 'eur',
            ], 200);
        }

        if (str_ends_with($request->url(), '/v1/payment_intents')) {
            BillingAutoRechargeSetting::query()
                ->where('company_id', (string) $company->getKey())
                ->update([
                    'enabled' => false,
                    'state' => BillingAutoRechargeSetting::STATE_DISABLED,
                    'armed' => false,
                    'config_version' => $setting->config_version + 1,
                ]);

            $topupId = data_get($request->data(), 'metadata.topup_id');
            $topup = BillingTopup::query()->whereKey($topupId)->firstOrFail();

            return Http::response($this->paymentIntent($company, $topup, [
                'id' => 'pi_auto_submitted',
                'amount' => 1055,
                'amount_received' => 1055,
                'total_details' => ['amount_tax' => 0],
            ]), 200);
        }

        $topup = BillingTopup::query()->where('stripe_payment_intent_id', 'pi_auto_submitted')->firstOrFail();

        return Http::response($this->paymentIntent($company, $topup, [
            'id' => 'pi_auto_submitted',
            'amount' => 1055,
            'amount_received' => 1055,
            'total_details' => ['amount_tax' => 0],
        ]), 200);
    });

    $result = app(AutoRechargePaymentService::class)->attempt((string) $company->getKey());

    expect($result)->not->toBeNull()
        ->and(BillingTopup::query()->sole()->status)->toBe(BillingTopup::STATUS_PAID)
        ->and(BillingWallet::query()->sole()->balance_amount)->toBe('10.000000000000')
        ->and(BillingTransaction::query()->where('kind', 'topup_credit')->count())->toBe(1)
        ->and(BillingAutoRechargeSetting::query()->sole()->enabled)->toBeFalse()
        ->and(BillingAutoRechargeSetting::query()->sole()->state)->toBe(BillingAutoRechargeSetting::STATE_DISABLED);
});

it('resumes with the frozen automatic threshold instead of the mutable latest threshold', function (): void {
    $company = $this->billingCompany();
    $wallet = $this->walletWithCustomer($company, true);
    $wallet->forceFill(['balance_amount' => '7.000000000000', 'revision' => 2])->save();
    $setting = automaticSetting($company, ['threshold' => '20.000000000000']);
    $queuedId = 'btop_'.(string) Str::ulid();
    $this->pendingTopup($company, [
        'id' => $queuedId,
        'status' => BillingTopup::STATUS_QUEUED,
        'funding_source' => 'automatic',
        'auto_recharge_setting_id' => $setting->getKey(),
        'auto_recharge_config_version' => $setting->config_version,
        'auto_recharge_episode_id' => $setting->episode_id,
        'auto_recharge_threshold' => '5.000000000000',
        'consent_version' => 'consent',
        'credit_amount' => '10.000000000000',
        'fee_amount' => '0.550000000000',
        'subtotal_amount' => '10.550000000000',
        'credit_minor' => 1000,
        'fee_minor' => 55,
        'subtotal_minor' => 1055,
        'tax_amount' => '0.000000000000',
        'tax_minor' => 0,
        'total_amount' => '10.550000000000',
        'total_minor' => 1055,
        'tax_calculation_ref' => 'taxcalc_frozen',
        'idempotency_key' => 'automatic_topup:'.$queuedId,
    ]);
    Http::fake();

    expect(app(AutoRechargePaymentService::class)->attempt((string) $company->getKey()))->toBeNull()
        ->and(BillingTopup::query()->sole()->status)->toBe(BillingTopup::STATUS_CANCELLED)
        ->and(BillingAutoRechargeSetting::query()->sole()->state)->toBe(BillingAutoRechargeSetting::STATE_IDLE);

    Http::assertNothingSent();
});

it('cancels a queued automatic top-up before authorization when the option is already disabled', function (): void {
    $company = $this->billingCompany();
    $this->walletWithCustomer($company, true);
    $setting = automaticSetting($company, [
        'enabled' => false,
        'state' => BillingAutoRechargeSetting::STATE_DISABLED,
        'armed' => false,
    ]);
    $queuedId = 'btop_'.(string) Str::ulid();
    $this->pendingTopup($company, [
        'id' => $queuedId,
        'status' => BillingTopup::STATUS_QUEUED,
        'funding_source' => 'automatic',
        'auto_recharge_setting_id' => $setting->getKey(),
        'auto_recharge_config_version' => 1,
        'auto_recharge_episode_id' => 'arep_'.(string) Str::ulid(),
        'auto_recharge_threshold' => '5.000000000000',
        'consent_version' => 'consent',
        'idempotency_key' => 'automatic_topup:'.$queuedId,
    ]);
    Http::fake();

    expect(app(AutoRechargePaymentService::class)->attempt((string) $company->getKey()))->toBeNull()
        ->and(BillingTopup::query()->sole()->status)->toBe(BillingTopup::STATUS_CANCELLED);

    Http::assertNothingSent();
});
