<?php

declare(strict_types=1);

namespace App\Actions\v1\Billing;

use App\Http\Requests\v1\Billing\QuoteTopupBillingRequest;
use App\Http\Resources\v1\Billing\TopupQuoteResource;
use App\Models\Company;
use App\Models\User;
use App\Services\Billing\BillingConfig;
use App\Services\Billing\BillingException;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\Data\TopupQuote;
use App\Services\Billing\FinancialPolicy;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class QuoteTopupBillingAction
{
    use AsAction;

    public function __construct(
        private readonly BillingConfig $billing,
        private readonly BillingLedger $ledger,
        private readonly FinancialPolicy $policy,
    ) {}

    public function handle(Company $company, User $user, string $creditAmount): TopupQuote
    {
        $this->billing->assertEnabled();
        $this->policy->assertCanManageWallet($user, $company);

        return $this->ledger->quoteTopup($creditAmount);
    }

    public function asController(QuoteTopupBillingRequest $request, Company $company): JsonResponse
    {
        $user = $request->user();
        assert($user instanceof User);

        try {
            $quote = $this->handle($company, $user, (string) $request->validated('credit_amount'));

            return (new TopupQuoteResource($quote))->response($request);
        } catch (BillingException $exception) {
            return $exception->render();
        }
    }
}
