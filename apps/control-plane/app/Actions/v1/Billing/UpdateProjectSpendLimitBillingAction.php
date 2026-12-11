<?php

declare(strict_types=1);

namespace App\Actions\v1\Billing;

use App\Http\Requests\v1\Billing\UpdateProjectSpendLimitBillingRequest;
use App\Http\Resources\v1\Billing\SpendLimitResource;
use App\Models\Project;
use App\Models\User;
use App\Services\Billing\BillingConfig;
use App\Services\Billing\BillingException;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\Data\ResetSchedule;
use App\Services\Billing\Data\SpendLimitSnapshot;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class UpdateProjectSpendLimitBillingAction
{
    use AsAction;

    public function __construct(
        private readonly BillingConfig $billing,
        private readonly BillingLedger $ledger,
    ) {}

    public function handle(Project $project, User $user, ?string $amount, ?ResetSchedule $reset): SpendLimitSnapshot
    {
        $this->billing->assertEnabled();

        return $this->ledger->setLimit((string) $project->getKey(), null, $amount, $reset, $user);
    }

    public function asController(UpdateProjectSpendLimitBillingRequest $request, Project $project): JsonResponse
    {
        $user = $request->user();
        assert($user instanceof User);
        $data = $request->validated();

        try {
            $reset = $data['reset'] === null ? null : ResetSchedule::fromArray($data['reset']);
            $snapshot = $this->handle($project, $user, $data['amount'] === null ? null : (string) $data['amount'], $reset);

            return (new SpendLimitResource($snapshot))->response($request);
        } catch (BillingException $exception) {
            return $exception->render();
        }
    }
}
