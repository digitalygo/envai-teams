<?php

declare(strict_types=1);

namespace App\Actions\v1\ApiKey;

use App\Http\Requests\v1\ApiKey\StoreApiKeyRequest;
use App\Http\Resources\v1\ApiKey\ApiKeyResource;
use App\Models\ApiKey;
use App\Models\Project;
use App\Models\User;
use App\Services\Auth\ApiKeyService;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\Data\ResetSchedule;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;

final class StoreApiKeyAction
{
    use AsAction;

    public function __construct(
        private readonly ApiKeyService $apiKeys,
        private readonly BillingLedger $ledger,
    ) {}

    /**
     * @return array{0: ApiKey, 1: string}
     */
    public function handle(Collection $data, Project $project, User $creator): array
    {
        $spendLimit = $data->get('spend_limit');

        return DB::transaction(function () use ($data, $project, $creator, $spendLimit): array {
            [$apiKey, $token] = $this->apiKeys->createForProject(
                $project,
                $creator,
                (string) $data->get('name'),
                $data->get('scopes') !== null ? (array) $data->get('scopes') : null,
                (string) ($data->get('expires_at') ?? '30d'),
            );

            if (is_array($spendLimit)) {
                $amount = $spendLimit['amount'] ?? null;
                $reset = $spendLimit['reset'] ?? null;

                $this->ledger->setLimit(
                    (string) $project->getKey(),
                    (string) $apiKey->getKey(),
                    $amount === null ? null : (string) $amount,
                    $reset === null ? null : ResetSchedule::fromArray((array) $reset),
                    $creator,
                );
            }

            return [$apiKey, $token];
        });
    }

    public function asController(StoreApiKeyRequest $request, ProjectContext $context): JsonResponse
    {
        $project = Project::query()->whereKey($context->projectId())->firstOrFail();
        $user = $request->user();

        [$apiKey, $token] = $this->handle(collect($request->validated()), $project, $user);

        $data = (new ApiKeyResource($apiKey))->resolve($request);
        $data['token'] = $token;

        return response()->json(['data' => $data], 201);
    }
}
