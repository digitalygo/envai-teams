<?php

declare(strict_types=1);

namespace App\Services\Billing\Payments;

use App\Models\BillingWebhookReceipt;
use App\Models\Company;
use App\Models\User;
use App\Services\Billing\BillingConfig;
use App\Services\Billing\BillingException;
use App\Services\Billing\FinancialPolicy;
use App\Services\Billing\Payments\Data\CheckoutSessionData;
use App\Services\Billing\Payments\Data\PaymentMethodSetupResult;
use Illuminate\Support\Str;

final class PaymentMethodSetupService
{
    public function __construct(
        private readonly BillingConfig $billing,
        private readonly BillingPaymentsConfig $payments,
        private readonly FinancialPolicy $policy,
        private readonly CompanyStripeCustomer $customers,
        private readonly StripeApi $stripe,
    ) {}

    public function create(Company $company, User $actor, string $consentVersion): PaymentMethodSetupResult
    {
        $this->payments->assertSetupConfigured();
        $this->policy->assertCanManageWallet($actor, $company);

        if (trim($consentVersion) === '') {
            throw new BillingException('billing_auto_recharge_consent_required', 422);
        }

        $companyId = (string) $company->getKey();
        $setupId = 'bset_'.(string) Str::ulid();
        $customerId = $this->customers->ensure($companyId);
        $metadata = [
            'company_id' => $companyId,
            'setup_id' => $setupId,
            'consent_version' => $consentVersion,
        ];

        $session = CheckoutSessionData::fromArray($this->stripe->createCheckoutSession([
            'mode' => 'setup',
            'customer' => $customerId,
            'allowed_payment_method_types' => $this->payments->checkoutPaymentMethodTypes(),
            'billing_address_collection' => 'required',
            'tax_id_collection' => ['enabled' => true],
            'customer_update' => ['name' => 'auto', 'address' => 'auto'],
            'success_url' => $this->payments->setupSuccessUrl($companyId),
            'cancel_url' => $this->payments->setupCancelUrl($companyId),
            'metadata' => $metadata,
            'setup_intent_data' => [
                'metadata' => $metadata,
            ],
        ], 'billing_setup_checkout:'.$setupId));

        if ($session->id === '' || $session->url === null || $session->mode !== 'setup') {
            throw new BillingException('billing_stripe_invalid_response', 502);
        }

        if ($session->livemode !== $this->billing->stripeLivemode()) {
            throw new BillingException('billing_topup_mode_mismatch', 409);
        }

        if ($session->customerId !== null && $session->customerId !== $customerId) {
            throw new BillingException('billing_topup_conflict', 409);
        }

        BillingWebhookReceipt::query()->create([
            'event_id' => 'billing_setup:'.$setupId,
            'event_type' => 'billing.setup.requested',
            'object_id' => $session->id,
            'payload_hash' => hash('sha256', $setupId.'|'.$session->id),
            'state' => 'processed',
            'company_id' => $companyId,
            'topup_id' => null,
            'livemode' => $session->livemode,
            'attempts' => 0,
            'last_error_code' => null,
            'received_at' => now(),
            'processed_at' => now(),
        ]);

        return new PaymentMethodSetupResult($setupId, (string) $session->url, $consentVersion);
    }
}
