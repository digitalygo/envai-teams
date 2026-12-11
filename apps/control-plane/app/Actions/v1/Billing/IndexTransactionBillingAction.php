<?php

declare(strict_types=1);

namespace App\Actions\v1\Billing;

use App\Http\Requests\v1\Billing\IndexTransactionBillingRequest;
use App\Http\Resources\v1\Billing\TransactionCollection;
use App\Models\BillingTransaction;
use App\Models\Company;
use App\Models\User;
use App\Services\Billing\BillingException;
use App\Services\Billing\FinancialPolicy;
use App\Services\Billing\Payments\BillingPaymentsConfig;
use Illuminate\Http\JsonResponse;
use Illuminate\Pagination\LengthAwarePaginator;
use Lorisleiva\Actions\Concerns\AsAction;

final class IndexTransactionBillingAction
{
    use AsAction;

    public function __construct(
        private readonly FinancialPolicy $policy,
        private readonly BillingPaymentsConfig $payments,
    ) {}

    public function handle(Company $company, User $user, int $perPage = 25, int $page = 1): LengthAwarePaginator
    {
        $this->policy->assertCanManageWallet($user, $company);

        if (! $this->payments->enabled()) {
            return new LengthAwarePaginator([], 0, $perPage, $page);
        }

        return BillingTransaction::query()
            ->where('company_id', $company->getKey())
            ->with('topup')
            ->orderByDesc('occurred_at')
            ->orderByDesc('id')
            ->paginate($perPage, ['*'], 'page', $page);
    }

    public function asController(IndexTransactionBillingRequest $request, Company $company): JsonResponse
    {
        $user = $request->user();
        assert($user instanceof User);
        $data = $request->validated();

        try {
            $transactions = $this->handle(
                $company,
                $user,
                (int) ($data['per_page'] ?? 25),
                (int) ($data['page'] ?? 1),
            );

            return (new TransactionCollection($transactions))->response($request);
        } catch (BillingException $exception) {
            return $exception->render();
        }
    }
}
