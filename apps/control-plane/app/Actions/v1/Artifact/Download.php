<?php

declare(strict_types=1);

namespace App\Actions\v1\Artifact;

use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Http\Response;
use Illuminate\Support\Facades\Storage;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpFoundation\ResponseHeaderBag;

final class Download
{
    use AsAction;

    /**
     * Resolve the artifact content across both artifact disks.
     *
     * ArtifactStorageService stores SVGs on the "local" disk and other
     * generated images on the "public" disk, both under "generated/".
     * Returns null when the file exists on neither disk.
     */
    public function handle(string $path): ?string
    {
        foreach (['local', 'public'] as $disk) {
            $storage = Storage::disk($disk);

            if ($storage->exists($path)) {
                $content = $storage->get($path);

                return $content === false ? null : $content;
            }
        }

        return null;
    }

    public function asController(Request $request): Response|JsonResponse
    {
        $path = $request->query('path', '');

        if ($path === '' || $path === '0') {
            return response()->json([
                'error' => [
                    'type' => 'invalid_request',
                    'message' => 'Missing path parameter.',
                ],
            ], 400);
        }

        if (! $this->isValidArtifactPath($path)) {
            return response()->json([
                'error' => [
                    'type' => 'invalid_request',
                    'message' => 'Invalid artifact path.',
                ],
            ], 400);
        }

        $content = $this->handle($path);

        if ($content === null) {
            return response()->json([
                'error' => [
                    'type' => 'not_found',
                    'message' => 'Artifact not found.',
                ],
            ], 404);
        }

        $mime = $this->detectMime($content);
        $filename = basename($path);

        return response($content, 200, [
            'Content-Type' => $mime,
            'Content-Disposition' => $filename
                ? ResponseHeaderBag::DISPOSITION_ATTACHMENT.'; filename="'.$filename.'"'
                : ResponseHeaderBag::DISPOSITION_ATTACHMENT,
            'X-Content-Type-Options' => 'nosniff',
            'Content-Security-Policy' => "default-src 'none'; style-src 'unsafe-inline'",
        ]);
    }

    private function isValidArtifactPath(string $path): bool
    {
        if (! str_starts_with($path, 'generated/')) {
            return false;
        }

        if (str_contains($path, '..')) {
            return false;
        }

        $normalized = preg_replace('#/+#', '/', $path);

        return $normalized !== null && $normalized === $path;
    }

    private function detectMime(string $content): string
    {
        $finfo = new \finfo(FILEINFO_MIME_TYPE);
        $mime = $finfo->buffer($content);

        return $mime !== false ? $mime : 'application/octet-stream';
    }
}
