<?php

declare(strict_types=1);

namespace App\Actions\v1\WorkspaceFile;

use App\Http\Requests\v1\WorkspaceFile\ConvertToPdfWorkspaceFileRequest;
use App\Models\Workspace;
use App\Services\FakeFilesystem\FakeFilesystemClient;
use App\Services\FakeFilesystem\WorkspaceFileService;
use App\Services\Pdf\Contracts\PdfConverter;
use Illuminate\Http\Response;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpFoundation\ResponseHeaderBag;

final class ConvertToPdfWorkspaceFileAction
{
    use AsAction;

    /**
     * @return array{content: string, name: string}
     */
    public function handle(string $workspaceId, string $path): array
    {
        return $this->files()->convertSource($workspaceId, $path);
    }

    public function asController(ConvertToPdfWorkspaceFileRequest $request, Workspace $workspace): Response
    {
        $source = $this->handle($workspace->getKey(), (string) $request->validated('path'));
        $pdf = app(PdfConverter::class)->convert($source['content'], $source['name']);

        return response($pdf, 200, [
            'Content-Type' => 'application/pdf',
            'Content-Disposition' => ResponseHeaderBag::DISPOSITION_ATTACHMENT.'; filename="'.$this->pdfFilename($source['name']).'"',
            'Content-Length' => (string) strlen($pdf),
            'X-Content-Type-Options' => 'nosniff',
        ]);
    }

    private function pdfFilename(string $name): string
    {
        $clean = preg_replace('/[\x00-\x1f\x7f"]/', '', pathinfo($name, PATHINFO_FILENAME));

        if ($clean === null || $clean === '' || $clean === '.' || $clean === '..') {
            return 'document.pdf';
        }

        return $clean.'.pdf';
    }

    private function files(): WorkspaceFileService
    {
        return new WorkspaceFileService(FakeFilesystemClient::fromConfig());
    }
}
