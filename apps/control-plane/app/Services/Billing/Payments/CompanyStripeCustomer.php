<?php

declare(strict_types=1);

namespace App\Services\Billing\Payments;

use App\Models\BillingWallet;
use App\Services\Billing\BillingException;
use App\Services\Billing\BillingWalletService;
use Illuminate\Support\Facades\DB;

final class CompanyStripeCustomer
{
    public function __construct(
        private readonly StripeApi $stripe,
        private readonly BillingWalletService $wallets,
    ) {}

    public function ensure(string $companyId): string
    {
        $wallet = BillingWallet::query()->where('company_id', $companyId)->first();
        $existing = $wallet?->stripe_customer_id;

        if (is_string($existing) && $existing !== '') {
            return $existing;
        }

        $customer = $this->stripe->createCustomer($companyId, 'billing_customer:'.$companyId);
        $customerId = is_string($customer['id'] ?? null) ? $customer['id'] : null;

        if ($customerId === null || $customerId === '') {
            throw new BillingException('billing_stripe_invalid_response', 502);
        }

        return DB::transaction(function () use ($companyId, $customerId): string {
            $wallet = $this->wallets->lockOrCreate($companyId);

            if ($wallet->stripe_customer_id === null) {
                $wallet->forceFill(['stripe_customer_id' => $customerId])->save();
            }

            return (string) $wallet->refresh()->stripe_customer_id;
        });
    }

    public function matches(BillingWallet $wallet, ?string $customerId): bool
    {
        if (! is_string($wallet->stripe_customer_id) || $wallet->stripe_customer_id === '') {
            return false;
        }

        return $customerId !== null && $wallet->stripe_customer_id === $customerId;
    }
}
