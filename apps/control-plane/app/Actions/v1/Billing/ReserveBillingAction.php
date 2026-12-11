<?php

declare(strict_types=1);

namespace App\Actions\v1\Billing;

use App\Http\Requests\v1\Billing\ReserveBillingRequest;
use App\Services\Billing\Internal\BillingInternalService;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class ReserveBillingAction
{
    use AsAction;

    public function __construct(private readonly BillingInternalService $billing) {}

    public function handle(array $data): array
    {
        return $this->billing->reserve($data);
    }

    public function asController(ReserveBillingRequest $request): JsonResponse
    {
        return response()->json(['data' => $this->handle($request->validated())]);
    }
}
