<?php

declare(strict_types=1);

namespace App\Actions\v1\Wiki;

use App\Http\Requests\v1\Wiki\UploadSourceWikiRequest;
use App\Http\Resources\v1\Wiki\WikiSourceResource;
use App\Models\Workspace;
use App\Services\Wiki\SourceUploadService;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class UploadSourceWikiAction
{
    use AsAction;

    public function asController(UploadSourceWikiRequest $request, Workspace $workspace): JsonResponse
    {
        $result = app(SourceUploadService::class)->accept($workspace, $request->file('file'), $request->validated('idempotency_key'));

        return (new WikiSourceResource($result))->response()->setStatusCode(202);
    }
}
