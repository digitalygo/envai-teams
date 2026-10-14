<?php

declare(strict_types=1);

namespace App\Actions\v1\Wiki;

use App\Http\Requests\v1\Wiki\GetOperationWikiRequest;
use App\Http\Resources\v1\Wiki\WikiOperationResource;
use App\Models\WikiOperation;
use App\Models\Workspace;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class GetOperationWikiAction
{
    use AsAction;

    public function handle(Collection $data, Workspace $workspace, string $operationId): WikiOperation
    {
        return WikiOperation::query()->where('workspace_id', $workspace->id)->whereKey($operationId)->firstOrFail();
    }

    public function asController(GetOperationWikiRequest $request, Workspace $workspace, string $operation_id): JsonResponse
    {
        $result = $this->handle(collect($request->validated()), $workspace, $operation_id);

        return (new WikiOperationResource($result))->response()->setStatusCode(200);
    }
}
