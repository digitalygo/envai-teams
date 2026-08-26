<?php

declare(strict_types=1);

namespace App\Actions\v1\WorkspaceFile;

use App\Http\Requests\v1\WorkspaceFile\DeleteWorkspaceFileRequest;
use App\Models\Workspace;
use App\Services\FakeFilesystem\FakeFilesystemClient;
use App\Services\FakeFilesystem\WorkspaceFileService;
use Illuminate\Http\Response;
use Lorisleiva\Actions\Concerns\AsAction;

final class DeleteWorkspaceFileAction
{
    use AsAction;

    public function handle(string $workspaceId, string $path, bool $recursive): void
    {
        $this->files()->destroy($workspaceId, $path, $recursive);
    }

    public function asController(DeleteWorkspaceFileRequest $request, Workspace $workspace): Response
    {
        $this->handle(
            $workspace->getKey(),
            (string) $request->validated('path'),
            $request->boolean('recursive'),
        );

        return response()->noContent();
    }

    private function files(): WorkspaceFileService
    {
        return new WorkspaceFileService(FakeFilesystemClient::fromConfig());
    }
}
