<?php

declare(strict_types=1);

namespace App\Actions\v1\Billing;

use App\Http\Requests\v1\Billing\GetProjectSpendLimitBillingRequest;
use App\Http\Resources\v1\Billing\SpendLimitResource;
use App\Models\Project;
use App\Models\User;
use App\Services\Billing\BillingConfig;
use App\Services\Billing\BillingException;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\Data\SpendLimitSnapshot;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class GetProjectSpendLimitBillingAction
{
    use AsAction;

    public function __construct(
        private readonly BillingConfig $billing,
        private readonly BillingLedger $ledger,
    ) {}

    public function handle(Project $project, User $user): SpendLimitSnapshot
    {
        $this->billing->assertEnabled();

        return $this->ledger->getLimit((string) $project->getKey(), null, $user);
    }

    public function asController(GetProjectSpendLimitBillingRequest $request, Project $project): JsonResponse
    {
        $user = $request->user();
        assert($user instanceof User);

        try {
            return (new SpendLimitResource($this->handle($project, $user)))->response($request);
        } catch (BillingException $exception) {
            return $exception->render();
        }
    }
}
