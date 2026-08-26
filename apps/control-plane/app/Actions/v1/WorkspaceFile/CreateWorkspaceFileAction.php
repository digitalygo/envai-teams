<?php

declare(strict_types=1);

namespace App\Actions\v1\WorkspaceFile;

use App\Http\Requests\v1\WorkspaceFile\CreateWorkspaceFileRequest;
use App\Http\Resources\v1\WorkspaceFile\WorkspaceFileResource;
use App\Models\Workspace;
use App\Services\FakeFilesystem\Data\WorkspaceFileData;
use App\Services\FakeFilesystem\FakeFilesystemClient;
use App\Services\FakeFilesystem\WorkspaceFileService;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class CreateWorkspaceFileAction
{
    use AsAction;

    /**
     * @return array{descriptor: WorkspaceFileData, entries: list<WorkspaceFileData>|null, content: string|null}
     */
    public function handle(string $workspaceId, string $path, string $content): array
    {
        $files = $this->files();
        $files->create($workspaceId, $path, $content);

        return $files->index($workspaceId, $path);
    }

    public function asController(CreateWorkspaceFileRequest $request, Workspace $workspace): JsonResponse
    {
        $result = $this->handle(
            $workspace->getKey(),
            (string) $request->validated('path'),
            (string) $request->validated('content'),
        );

        return (new WorkspaceFileResource($result['descriptor']))
            ->response()
            ->setStatusCode(201);
    }

    private function files(): WorkspaceFileService
    {
        return new WorkspaceFileService(FakeFilesystemClient::fromConfig());
    }
}
