<?php

declare(strict_types=1);

namespace App\Actions\v1\WorkspaceFile;

use App\Http\Requests\v1\WorkspaceFile\DownloadWorkspaceFileRequest;
use App\Models\Workspace;
use App\Services\FakeFilesystem\WorkspaceFileService;
use Illuminate\Http\Response;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpFoundation\ResponseHeaderBag;
use Symfony\Component\HttpFoundation\StreamedResponse;

final class DownloadWorkspaceFileAction
{
    use AsAction;

    public function handle(string $workspaceId, string $path): array
    {
        return $this->files()->download($workspaceId, $path);
    }

    public function asController(DownloadWorkspaceFileRequest $request, Workspace $workspace): Response|StreamedResponse
    {
        $result = $this->handle($workspace->getKey(), (string) $request->validated('path'));

        if ($result['chunks'] !== null) {
            $chunks = $result['chunks'];

            return response()->streamDownload(
                static function () use ($chunks): void {
                    foreach ($chunks as $chunk) {
                        echo $chunk;
                    }
                },
                $this->safeFilename($result['descriptor']->name),
                [
                    'Content-Type' => $result['contentType'],
                    'Content-Length' => (string) $result['size'],
                    'Cache-Control' => 'private, no-store',
                    'X-Content-Type-Options' => 'nosniff',
                ],
            );
        }

        return response($result['content'], 200, [
            'Content-Type' => $this->contentType($result['content'], $result['descriptor']->mimeType, $result['contentType']),
            'Content-Disposition' => ResponseHeaderBag::DISPOSITION_ATTACHMENT.'; filename="'.$this->safeFilename($result['descriptor']->name).'"',
            'Content-Length' => (string) $result['size'],
            'Cache-Control' => 'private, no-store',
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
        return app(WorkspaceFileService::class);
    }
}
