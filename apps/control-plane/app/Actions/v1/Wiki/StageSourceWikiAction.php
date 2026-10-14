<?php

declare(strict_types=1);

namespace App\Actions\v1\Wiki;

use App\Http\Requests\v1\Wiki\StageSourceWikiRequest;
use App\Http\Resources\v1\Wiki\WikiSourceResource;
use App\Models\WikiSource;
use App\Models\Workspace;
use App\Services\Wiki\SourceStagingService;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class StageSourceWikiAction
{
    use AsAction;

    public function handle(Collection $data, Workspace $workspace): WikiSource
    {
        return app(SourceStagingService::class)->withdraw($workspace->id, $data['file_id']);
    }

    public function asController(StageSourceWikiRequest $request, Workspace $workspace): JsonResponse
    {
        $result = $this->handle(collect($request->validated()), $workspace);

        return (new WikiSourceResource($result))->response()->setStatusCode(200);
    }
}
