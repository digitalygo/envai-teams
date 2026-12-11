<?php

declare(strict_types=1);

namespace App\Actions\v1\Billing;

use App\Http\Requests\v1\Billing\ReleaseBillingRequest;
use App\Services\Billing\Internal\BillingInternalService;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class ReleaseBillingAction
{
    use AsAction;

    public function __construct(private readonly BillingInternalService $billing) {}

    public function handle(string $reservation, array $data): array
    {
        return $this->billing->release($reservation, $data);
    }

    public function asController(ReleaseBillingRequest $request, string $reservation): JsonResponse
    {
        return response()->json(['data' => $this->handle($reservation, $request->validated())]);
    }
}
