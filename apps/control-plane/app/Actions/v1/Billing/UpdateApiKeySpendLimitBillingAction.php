<?php

declare(strict_types=1);

namespace App\Actions\v1\Billing;

use App\Http\Requests\v1\Billing\UpdateApiKeySpendLimitBillingRequest;
use App\Http\Resources\v1\Billing\SpendLimitResource;
use App\Models\ApiKey;
use App\Models\User;
use App\Services\Billing\BillingConfig;
use App\Services\Billing\BillingException;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\Data\ResetSchedule;
use App\Services\Billing\Data\SpendLimitSnapshot;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Lorisleiva\Actions\Concerns\AsAction;

final class UpdateApiKeySpendLimitBillingAction
{
    use AsAction;

    public function __construct(
        private readonly BillingConfig $billing,
        private readonly BillingLedger $ledger,
    ) {}

    public function handle(ApiKey $apiKey, User $user, ?string $amount, ?ResetSchedule $reset): SpendLimitSnapshot
    {
        $this->billing->assertEnabled();

        return $this->ledger->setLimit(
            (string) $apiKey->project_id,
            (string) $apiKey->getKey(),
            $amount,
            $reset,
            $user,
        );
    }

    public function asController(UpdateApiKeySpendLimitBillingRequest $request): JsonResponse
    {
        $user = $request->user();
        assert($user instanceof User);
        $data = $request->validated();

        try {
            $apiKey = $this->resolveApiKey($request);
            $this->assertProjectHeader($request, $apiKey);
            $reset = $data['reset'] === null ? null : ResetSchedule::fromArray($data['reset']);
            $snapshot = $this->handle(
                $apiKey,
                $user,
                $data['amount'] === null ? null : (string) $data['amount'],
                $reset,
            );

            return (new SpendLimitResource($snapshot))->response($request);
        } catch (BillingException $exception) {
            return $exception->render();
        }
    }

    private function resolveApiKey(Request $request): ApiKey
    {
        $apiKey = $request->route('apiKey');

        if ($apiKey instanceof ApiKey) {
            return $apiKey;
        }

        return ApiKey::query()->findOrFail((string) $apiKey);
    }

    private function assertProjectHeader(Request $request, ApiKey $apiKey): void
    {
        $projectId = $request->header('X-Envai-Project-Id');

        if (! is_string($projectId) || $projectId === '') {
            throw new BillingException('billing_project_header_required', 422);
        }

        if ($projectId !== (string) $apiKey->project_id) {
            throw new BillingException('billing_project_mismatch', 404);
        }
    }
}
