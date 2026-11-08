<?php

declare(strict_types=1);

namespace App\Services\Billing\Payments;

use App\Models\BillingTopup;
use App\Models\Company;
use App\Models\User;
use App\Services\Billing\BillingConfig;
use App\Services\Billing\BillingException;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\FinancialPolicy;
use App\Services\Billing\Payments\Data\CheckoutSessionData;
use App\Services\Billing\Payments\Data\TopupCheckoutResult;
use Illuminate\Support\Str;

final class TopupCheckoutService
{
    public function __construct(
        private readonly BillingConfig $billing,
        private readonly BillingPaymentsConfig $payments,
        private readonly BillingLedger $ledger,
        private readonly FinancialPolicy $policy,
        private readonly CompanyStripeCustomer $customers,
        private readonly StripeApi $stripe,
    ) {}

    public function create(
        Company $company,
        User $actor,
        string $creditAmount,
        string $quoteVersion,
        ?string $consentVersion = null,
    ): TopupCheckoutResult {
        $this->payments->assertPaymentConfigured();
        $this->policy->assertCanManageWallet($actor, $company);

        $quote = $this->ledger->quoteTopup($creditAmount);

        if (! hash_equals($quote->quoteVersion, $quoteVersion)) {
            throw new BillingException('billing_quote_stale', 409);
        }

        $customerId = $this->customers->ensure((string) $company->getKey());
        $taxCode = $this->payments->taxCode();
        $topupId = 'btop_'.(string) Str::ulid();
        $metadata = [
            'company_id' => (string) $company->getKey(),
            'topup_id' => $topupId,
            'funding_source' => 'manual',
            'quote_version' => $quote->quoteVersion,
            'credit_minor' => (string) $quote->creditMinor,
            'fee_minor' => (string) $quote->feeMinor,
        ];

        $topup = BillingTopup::query()->create([
            'id' => $topupId,
            'company_id' => (string) $company->getKey(),
            'created_by_user_id' => $actor->getKey(),
            'auto_recharge_setting_id' => null,
            'currency' => BillingConfig::CURRENCY,
            'credit_amount' => $quote->creditAmount,
            'fee_amount' => $quote->feeAmount,
            'subtotal_amount' => $quote->amountBeforeTax,
            'tax_amount' => null,
            'total_amount' => null,
            'credit_minor' => $quote->creditMinor,
            'fee_minor' => $quote->feeMinor,
            'subtotal_minor' => $quote->amountBeforeTaxMinor,
            'tax_minor' => null,
            'total_minor' => null,
            'fee_bps' => (int) config('billing.topup.fee_basis_points', 550),
            'fee_policy_version' => $quote->quoteVersion,
            'tax_policy_version' => $this->payments->version(),
            'tax_status' => 'stripe_tax_pending',
            'status' => BillingTopup::STATUS_PENDING,
            'funding_source' => 'manual',
            'stripe_checkout_session_id' => null,
            'stripe_payment_intent_id' => null,
            'stripe_customer_id' => $customerId,
            'stripe_livemode' => $this->billing->stripeLivemode(),
            'consent_version' => $consentVersion,
            'idempotency_key' => 'manual_topup:'.$topupId,
        ]);

        try {
            $session = CheckoutSessionData::fromArray($this->stripe->createCheckoutSession([
                'mode' => 'payment',
                'customer' => $customerId,
                'client_reference_id' => $topupId,
                'allowed_payment_method_types' => $this->payments->checkoutPaymentMethodTypes(),
                'line_items' => [[
                    'quantity' => 1,
                    'price_data' => [
                        'currency' => strtolower($quote->currency),
                        'unit_amount' => $quote->amountBeforeTaxMinor,
                        'tax_behavior' => 'exclusive',
                        'product_data' => [
                            'name' => 'Envai prepaid credit',
                            'description' => 'Prepaid credit of '.$quote->creditAmount.' EUR',
                            'tax_code' => $taxCode,
                        ],
                    ],
                ]],
                'automatic_tax' => ['enabled' => true],
                'tax_id_collection' => ['enabled' => true],
                'billing_address_collection' => 'required',
                'customer_update' => ['name' => 'auto', 'address' => 'auto'],
                'success_url' => $this->payments->checkoutSuccessUrl((string) $company->getKey()),
                'cancel_url' => $this->payments->checkoutCancelUrl((string) $company->getKey()),
                'metadata' => $metadata,
                'payment_intent_data' => [
                    'metadata' => $metadata,
                ],
            ], 'billing_checkout:'.$topupId));

            $this->assertSessionMatchesDraft($session, $topup, $quote->amountBeforeTaxMinor, $customerId);

            $topup->forceFill([
                'stripe_checkout_session_id' => $session->id,
                'stripe_customer_id' => $session->customerId ?? $customerId,
                'tax_status' => 'stripe_tax_pending',
            ])->save();

            return new TopupCheckoutResult(
                $topupId,
                (string) $session->url,
                $quote,
                'stripe_tax_pending',
            );
        } catch (\Throwable $exception) {
            $this->markCancelled($topup);

            throw $exception;
        }
    }

    private function assertSessionMatchesDraft(
        CheckoutSessionData $session,
        BillingTopup $topup,
        int $subtotalMinor,
        string $customerId,
    ): void {
        if ($session->id === '' || $session->url === null) {
            throw new BillingException('billing_stripe_invalid_response', 502);
        }

        if ($session->mode !== 'payment' || $session->currency !== BillingConfig::CURRENCY) {
            throw new BillingException('billing_checkout_invalid', 409);
        }

        if ($session->livemode !== $this->billing->stripeLivemode()) {
            throw new BillingException('billing_topup_mode_mismatch', 409);
        }

        if ($session->amountSubtotal !== 0 && $session->amountSubtotal !== $subtotalMinor) {
            throw new BillingException('billing_topup_conflict', 409);
        }

        if ($session->customerId !== null && $session->customerId !== $customerId) {
            throw new BillingException('billing_topup_conflict', 409);
        }

        if (($session->metadata['topup_id'] ?? null) !== (string) $topup->getKey()
            || ($session->metadata['company_id'] ?? null) !== (string) $topup->company_id) {
            throw new BillingException('billing_topup_conflict', 409);
        }
    }

    private function markCancelled(BillingTopup $topup): void
    {
        $fresh = BillingTopup::query()->whereKey($topup->getKey())->first();

        if ($fresh === null || $fresh->credited_at !== null || $fresh->reversed_at !== null) {
            return;
        }

        if ((string) $fresh->status === BillingTopup::STATUS_PENDING && $fresh->stripe_checkout_session_id === null) {
            $fresh->forceFill(['status' => BillingTopup::STATUS_CANCELLED])->save();
        }
    }
}
