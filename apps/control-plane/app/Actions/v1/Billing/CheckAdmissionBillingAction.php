<?php

declare(strict_types=1);

namespace App\Actions\v1\Billing;

use App\Http\Requests\v1\Billing\CheckAdmissionBillingRequest;
use App\Services\Billing\Internal\BillingInternalService;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class CheckAdmissionBillingAction
{
    use AsAction;

    public function __construct(private readonly BillingInternalService $billing) {}

    public function handle(array $data): array
    {
        return $this->billing->checkAdmission($data);
    }

    public function asController(CheckAdmissionBillingRequest $request): JsonResponse
    {
        return response()->json(['data' => $this->handle($request->validated())]);
    }
}
