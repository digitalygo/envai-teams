<?php

declare(strict_types=1);

namespace App\Actions\v1\Wiki;

use App\Http\Requests\v1\Wiki\StageSourceWikiRequest;
use App\Http\Resources\v1\Wiki\WikiSourceResource;
use App\Models\Workspace;
use App\Services\Wiki\SourceStagingService;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class StageSourceWikiAction
{
    use AsAction;

    public function asController(StageSourceWikiRequest $request, Workspace $workspace): JsonResponse
    {
        $result = app(SourceStagingService::class)->withdraw($workspace->id, $request->validated('file_id'));

        return (new WikiSourceResource($result))->response()->setStatusCode(200);
    }
}
