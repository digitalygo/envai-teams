<?php

declare(strict_types=1);

namespace App\Actions\v1\WorkspaceFile;

use App\Http\Requests\v1\WorkspaceFile\DownloadWorkspaceFileRequest;
use App\Models\Workspace;
use App\Services\FakeFilesystem\Data\WorkspaceFileData;
use App\Services\FakeFilesystem\FakeFilesystemClient;
use App\Services\FakeFilesystem\WorkspaceFileService;
use Illuminate\Http\Response;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpFoundation\ResponseHeaderBag;

final class DownloadWorkspaceFileAction
{
    use AsAction;

    /**
     * @return array{descriptor: WorkspaceFileData, content: string, contentType: string}
     */
    public function handle(string $workspaceId, string $path): array
    {
        return $this->files()->download($workspaceId, $path);
    }

    public function asController(DownloadWorkspaceFileRequest $request, Workspace $workspace): Response
    {
        $result = $this->handle($workspace->getKey(), (string) $request->validated('path'));

        return response($result['content'], 200, [
            'Content-Type' => $this->contentType($result['content'], $result['descriptor']->mimeType, $result['contentType']),
            'Content-Disposition' => ResponseHeaderBag::DISPOSITION_ATTACHMENT.'; filename="'.$this->safeFilename($result['descriptor']->name).'"',
            'Content-Length' => (string) strlen($result['content']),
            'X-Content-Type-Options' => 'nosniff',
        ]);
    }

    private function contentType(string $content, ?string $descriptorMime, string $detectedType): string
    {
        if ($descriptorMime !== null) {
            return $descriptorMime;
        }

        if ($detectedType !== '') {
            return $detectedType;
        }

        $finfo = new \finfo(FILEINFO_MIME_TYPE);
        $detected = $finfo->buffer($content);

        return is_string($detected) && $detected !== '' ? $detected : 'application/octet-stream';
    }

    private function safeFilename(string $name): string
    {
        $clean = preg_replace('/[\x00-\x1f\x7f"]/', '', $name);

        if ($clean === null || $clean === '' || $clean === '.' || $clean === '..') {
            return 'download';
        }

        return $clean;
    }

    private function files(): WorkspaceFileService
    {
        return new WorkspaceFileService(FakeFilesystemClient::fromConfig());
    }
}
