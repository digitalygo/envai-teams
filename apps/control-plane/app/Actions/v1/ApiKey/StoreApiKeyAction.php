<?php

declare(strict_types=1);

namespace App\Actions\v1\ApiKey;

use App\Http\Requests\v1\ApiKey\StoreApiKeyRequest;
use App\Http\Resources\v1\ApiKey\ApiKeyResource;
use App\Models\ApiKey;
use App\Models\Project;
use App\Models\User;
use App\Services\Auth\ApiKeyService;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class StoreApiKeyAction
{
    use AsAction;

    public function __construct(
        private readonly ApiKeyService $apiKeys,
    ) {}

    /**
     * @return array{0: ApiKey, 1: string}
     */
    public function handle(Collection $data, Project $project, User $creator): array
    {
        return $this->apiKeys->createForProject(
            $project,
            $creator,
            (string) $data->get('name'),
            $data->get('scopes') !== null ? (array) $data->get('scopes') : null,
            (string) ($data->get('expires_at') ?? '30d'),
        );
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
