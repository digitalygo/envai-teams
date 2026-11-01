<?php

declare(strict_types=1);

namespace App\Actions\v1\Billing;

use App\Http\Requests\v1\Billing\StoreTopupBillingRequest;
use App\Http\Resources\v1\Billing\TopupCheckoutResource;
use App\Models\Company;
use App\Models\User;
use App\Services\Billing\BillingException;
use App\Services\Billing\Payments\Data\TopupCheckoutResult;
use App\Services\Billing\Payments\TopupCheckoutService;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class StoreTopupBillingAction
{
    use AsAction;

    public function __construct(private readonly TopupCheckoutService $checkout) {}

    public function handle(
        Company $company,
        User $user,
        string $creditAmount,
        string $quoteVersion,
        ?string $consentVersion = null,
    ): TopupCheckoutResult {
        return $this->checkout->create($company, $user, $creditAmount, $quoteVersion, $consentVersion);
    }

    public function asController(StoreTopupBillingRequest $request, Company $company): JsonResponse
    {
        $user = $request->user();
        assert($user instanceof User);
        $data = $request->validated();

        try {
            $result = $this->handle(
                $company,
                $user,
                (string) $data['credit_amount'],
                (string) $data['quote_version'],
                isset($data['consent_version']) ? (string) $data['consent_version'] : null,
            );

            return (new TopupCheckoutResource($result))->response($request);
        } catch (BillingException $exception) {
            return $exception->render();
        }
    }
}
