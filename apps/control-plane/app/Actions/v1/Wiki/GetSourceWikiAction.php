<?php

declare(strict_types=1);

namespace App\Actions\v1\Wiki;

use App\Http\Requests\v1\Wiki\GetSourceWikiRequest;
use App\Http\Resources\v1\Wiki\WikiSourceResource;
use App\Models\WikiSource;
use App\Models\Workspace;
use App\Services\Wiki\StagedOriginalGuard;
use App\Services\Wiki\WikiException;
use App\Services\Wiki\WikiMode;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class GetSourceWikiAction
{
    use AsAction;

    public function handle(Collection $data, Workspace $workspace, string $fileId): WikiSource
    {
        if (! WikiMode::any()) {
            throw new WikiException('forbidden_scope', 403);
        }
        $source = WikiSource::query()->where('workspace_id', $workspace->id)->whereKey($fileId)->firstOrFail();
        if (! WikiMode::managed()) {
            StagedOriginalGuard::assertVisible($source);
        }

        return $source;
    }

    public function asController(GetSourceWikiRequest $request, Workspace $workspace, string $file_id): JsonResponse
    {
        $result = $this->handle(collect($request->validated()), $workspace, $file_id);

        return (new WikiSourceResource($result))->response()->setStatusCode(200);
    }
}
