<?php

declare(strict_types=1);

namespace App\Actions\v1\Wiki;

use App\Http\Requests\v1\Wiki\GetOperationWikiRequest;
use App\Http\Resources\v1\Wiki\WikiOperationResource;
use App\Models\WikiOperation;
use App\Models\Workspace;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class GetOperationWikiAction
{
    use AsAction;

    public function asController(GetOperationWikiRequest $request, Workspace $workspace, string $operation_id): JsonResponse
    {
        $result = WikiOperation::query()->where('workspace_id', $workspace->id)->whereKey($operation_id)->firstOrFail();

        return (new WikiOperationResource($result))->response()->setStatusCode(200);
    }
}
