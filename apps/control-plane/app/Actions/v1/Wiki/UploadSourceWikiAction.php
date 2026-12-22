<?php

declare(strict_types=1);

namespace App\Actions\v1\Wiki;

use App\Http\Requests\v1\Wiki\UploadSourceWikiRequest;
use App\Http\Resources\v1\Wiki\WikiSourceResource;
use App\Models\WikiSource;
use App\Models\Workspace;
use App\Services\Tenancy\ProjectContext;
use App\Services\Wiki\SourceUploadService;
use App\Services\Wiki\StagedOriginalGuard;
use App\Services\Wiki\WikiException;
use App\Services\Wiki\WikiMode;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class UploadSourceWikiAction
{
    use AsAction;

    public function handle(Collection $data, Workspace $workspace): WikiSource
    {
        if (! WikiMode::any()) {
            throw new WikiException('forbidden_scope', 403);
        }
        $processing = $data['processing'] ?? 'convert';
        if (! WikiMode::managed() && $processing !== 'original') {
            throw new WikiException('invalid_processing', 422);
        }

        $source = app(SourceUploadService::class)->accept($workspace, $data['file'], $data['idempotency_key'], app(ProjectContext::class), $processing);
        if (! WikiMode::managed()) {
            StagedOriginalGuard::assertVisible($source);
        }

        return $source;
    }

    public function asController(UploadSourceWikiRequest $request, Workspace $workspace): JsonResponse
    {
        $result = $this->handle(collect($request->validated()), $workspace);

        return (new WikiSourceResource($result))->response()->setStatusCode(202);
    }
}
