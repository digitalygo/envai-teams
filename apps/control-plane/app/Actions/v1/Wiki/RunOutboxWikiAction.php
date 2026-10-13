<?php

declare(strict_types=1);

namespace App\Actions\v1\Wiki;

use App\Http\Requests\v1\Wiki\RunOutboxWikiRequest;
use App\Http\Resources\v1\Wiki\WikiOperationResource;
use App\Models\Workspace;
use App\Services\Wiki\OperationService;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class RunOutboxWikiAction
{
    use AsAction;

    public function asController(RunOutboxWikiRequest $request, Workspace $workspace): JsonResponse
    {
        $result = app(OperationService::class)->accept($workspace, 'outbox', $request->validated('webhook_url'), $request->validated('idempotency_key'));

        return (new WikiOperationResource($result))->response()->setStatusCode(202);
    }
}
