<?php

declare(strict_types=1);

namespace App\Actions\v1\Billing;

use App\Http\Requests\v1\Billing\GetWalletBillingRequest;
use App\Http\Resources\v1\Billing\WalletResource;
use App\Models\Company;
use App\Models\User;
use App\Services\Billing\BillingException;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\Data\WalletSnapshot;
use App\Services\Billing\FinancialPolicy;
use App\Services\Billing\Money;
use App\Services\Billing\Payments\BillingPaymentsConfig;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class GetWalletBillingAction
{
    use AsAction;

    public function __construct(
        private readonly BillingLedger $ledger,
        private readonly FinancialPolicy $policy,
        private readonly BillingPaymentsConfig $payments,
    ) {}

    public function handle(Company $company, User $user): WalletSnapshot|array
    {
        $this->policy->assertCanManageWallet($user, $company);

        if (! $this->payments->enabled()) {
            return $this->capability($company);
        }

        return $this->ledger->walletSnapshot((string) $company->getKey());
    }

    public function asController(GetWalletBillingRequest $request, Company $company): JsonResponse
    {
        $user = $request->user();
        assert($user instanceof User);

        try {
            return (new WalletResource($this->handle($company, $user)))->response($request);
        } catch (BillingException $exception) {
            return $exception->render();
        }
    }

    private function capability(Company $company): array
    {
        return [
            'company_id' => (string) $company->getKey(),
            'currency' => 'EUR',
            'balance' => null,
            'reserved' => null,
            'available' => null,
            'revision' => 0,
            'enabled' => false,
            'payments_configured' => $this->payments->paymentsConfigured(),
            'payment_method_configured' => false,
            'financial_state' => null,
            'financial_review_reason' => null,
            'auto_recharge' => [
                'enabled' => false,
                'amount' => Money::fromDecimal((string) config('billing.auto_recharge.default_amount', '10'))->toDecimalString(),
                'threshold' => Money::fromDecimal((string) config('billing.auto_recharge.default_threshold', '5'))->toDecimalString(),
                'state' => 'disabled',
                'consent_version' => null,
            ],
            'capability' => [
                'configured' => false,
                'reason' => 'billing_disabled',
                'version' => $this->payments->version(),
            ],
        ];
    }
}
