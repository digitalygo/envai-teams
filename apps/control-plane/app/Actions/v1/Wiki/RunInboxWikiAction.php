<?php

declare(strict_types=1);

namespace App\Actions\v1\Wiki;

use App\Http\Requests\v1\Wiki\RunInboxWikiRequest;
use App\Http\Resources\v1\Wiki\WikiOperationResource;
use App\Models\WikiOperation;
use App\Models\Workspace;
use App\Services\Tenancy\ProjectContext;
use App\Services\Wiki\OperationService;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class RunInboxWikiAction
{
    use AsAction;

    public function handle(Collection $data, Workspace $workspace): WikiOperation
    {
        return app(OperationService::class)->accept($workspace, 'inbox', $data['webhook_url'], $data['idempotency_key'], app(ProjectContext::class));
    }

    public function asController(RunInboxWikiRequest $request, Workspace $workspace): JsonResponse
    {
        $result = $this->handle(collect($request->validated()), $workspace);

        return (new WikiOperationResource($result))->response()->setStatusCode(202);
    }
}
