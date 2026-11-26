<?php

declare(strict_types=1);

namespace App\Actions\v1\Billing;

use App\Http\Requests\v1\Billing\SettleBillingRequest;
use App\Services\Billing\Internal\BillingInternalService;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class SettleBillingAction
{
    use AsAction;

    public function __construct(private readonly BillingInternalService $billing) {}

    public function handle(string $reservation, array $data): array
    {
        return $this->billing->settle($reservation, $data);
    }

    public function asController(SettleBillingRequest $request, string $reservation): JsonResponse
    {
        return response()->json(['data' => $this->handle($reservation, $request->validated())]);
    }
}
