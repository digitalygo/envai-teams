<?php

declare(strict_types=1);

namespace App\Actions\v1\Workspace;

use App\Http\Requests\v1\Workspace\StoreWorkspaceRequest;
use App\Http\Resources\v1\Workspace\WorkspaceResource;
use App\Models\Workspace;
use App\Services\FakeFilesystem\FakeFilesystemClient;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\Log;
use Lorisleiva\Actions\Concerns\AsAction;
use Throwable;

final class StoreWorkspaceAction
{
    use AsAction;

    public function handle(Collection $data, ProjectContext $context): Workspace
    {
        $workspace = new Workspace($data->only(['name', 'metadata'])->all());
        $workspace->forceFill([
            'project_id' => $context->projectId(),
            'created_by_user_id' => $context->actorUserId(),
        ]);
        $workspace->save();

        $this->scaffoldFakeFilesystem($workspace);

        return $workspace;
    }

    private function scaffoldFakeFilesystem(Workspace $workspace): void
    {
        $client = FakeFilesystemClient::fromConfig();

        if (! $client->configured()) {
            return;
        }

        try {
            $client->mkdir($workspace->getKey(), '/wiki');
            $client->mkdir($workspace->getKey(), '/skills');
        } catch (Throwable $e) {
            Log::warning('Failed to scaffold fake filesystem for workspace.', [
                'workspace_id' => $workspace->getKey(),
                'error' => $e->getMessage(),
            ]);
        }
    }

    public function asController(StoreWorkspaceRequest $request, ProjectContext $context): JsonResponse
    {
        $workspace = $this->handle(collect($request->validated()), $context);

        return (new WorkspaceResource($workspace))
            ->response()
            ->setStatusCode(201);
    }
}
