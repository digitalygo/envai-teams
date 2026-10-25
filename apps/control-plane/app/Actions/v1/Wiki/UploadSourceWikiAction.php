<?php

declare(strict_types=1);

namespace App\Actions\v1\Wiki;

use App\Http\Requests\v1\Wiki\UploadSourceWikiRequest;
use App\Http\Resources\v1\Wiki\WikiSourceResource;
use App\Models\WikiSource;
use App\Models\Workspace;
use App\Services\Tenancy\ProjectContext;
use App\Services\Wiki\SourceUploadService;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class UploadSourceWikiAction
{
    use AsAction;

    public function handle(Collection $data, Workspace $workspace): WikiSource
    {
        return app(SourceUploadService::class)->accept($workspace, $data['file'], $data['idempotency_key'], app(ProjectContext::class), $data['processing'] ?? 'convert');
    }

    public function asController(UploadSourceWikiRequest $request, Workspace $workspace): JsonResponse
    {
        $result = $this->handle(collect($request->validated()), $workspace);

        return (new WikiSourceResource($result))->response()->setStatusCode(202);
    }
}
