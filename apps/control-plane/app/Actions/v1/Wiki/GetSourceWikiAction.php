<?php

declare(strict_types=1);

namespace App\Actions\v1\Wiki;

use App\Http\Requests\v1\Wiki\GetSourceWikiRequest;
use App\Http\Resources\v1\Wiki\WikiSourceResource;
use App\Models\WikiSource;
use App\Models\Workspace;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class GetSourceWikiAction
{
    use AsAction;

    public function asController(GetSourceWikiRequest $request, Workspace $workspace, string $file_id): JsonResponse
    {
        $result = WikiSource::query()->where('workspace_id', $workspace->id)->whereKey($file_id)->firstOrFail();

        return (new WikiSourceResource($result))->response()->setStatusCode(200);
    }
}
