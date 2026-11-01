<?php

declare(strict_types=1);

namespace App\Actions\v1\Billing;

use App\Http\Requests\v1\Billing\SetupPaymentMethodBillingRequest;
use App\Http\Resources\v1\Billing\PaymentMethodSetupResource;
use App\Models\Company;
use App\Models\User;
use App\Services\Billing\BillingException;
use App\Services\Billing\Payments\Data\PaymentMethodSetupResult;
use App\Services\Billing\Payments\PaymentMethodSetupService;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class SetupPaymentMethodBillingAction
{
    use AsAction;

    public function __construct(private readonly PaymentMethodSetupService $setup) {}

    public function handle(Company $company, User $user, string $consentVersion): PaymentMethodSetupResult
    {
        return $this->setup->create($company, $user, $consentVersion);
    }

    public function asController(SetupPaymentMethodBillingRequest $request, Company $company): JsonResponse
    {
        $user = $request->user();
        assert($user instanceof User);

        try {
            $result = $this->handle($company, $user, (string) $request->validated('consent_version'));

            return (new PaymentMethodSetupResource($result))->response($request);
        } catch (BillingException $exception) {
            return $exception->render();
        }
    }
}
