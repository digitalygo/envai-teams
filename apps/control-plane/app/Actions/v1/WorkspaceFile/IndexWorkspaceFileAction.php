<?php

declare(strict_types=1);

namespace App\Actions\v1\WorkspaceFile;

use App\Http\Requests\v1\WorkspaceFile\IndexWorkspaceFileRequest;
use App\Http\Resources\v1\WorkspaceFile\WorkspaceFileResource;
use App\Models\Workspace;
use App\Services\FakeFilesystem\Data\WorkspaceFileData;
use App\Services\FakeFilesystem\FakeFilesystemClient;
use App\Services\FakeFilesystem\WorkspaceFileService;
use Lorisleiva\Actions\Concerns\AsAction;

final class IndexWorkspaceFileAction
{
    use AsAction;

    /**
     * @return array{descriptor: WorkspaceFileData, entries: list<WorkspaceFileData>|null, content: string|null}
     */
    public function handle(string $workspaceId, string $path): array
    {
        return $this->files()->index($workspaceId, $path);
    }

    public function asController(IndexWorkspaceFileRequest $request, Workspace $workspace): WorkspaceFileResource
    {
        $result = $this->handle($workspace->getKey(), (string) $request->validated('path'));

        return new WorkspaceFileResource(
            $result['descriptor'],
            entries: $result['entries'],
            content: $result['content'],
        );
    }

    private function files(): WorkspaceFileService
    {
        return new WorkspaceFileService(FakeFilesystemClient::fromConfig());
    }
}
