<?php

declare(strict_types=1);

namespace App\Actions\v1\Artifact;

use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Http\Response;
use Illuminate\Support\Facades\Storage;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpFoundation\ResponseHeaderBag;
use Throwable;

final class Download
{
    use AsAction;

    public function handle(string $path, string $disk = 'local'): ?string
    {
        return Storage::disk($disk)->get($path);
    }

    public function asController(Request $request): Response|JsonResponse
    {
        $path = $request->query('path', '');
        $disk = $request->query('disk', 'local');

        if (! is_string($path) || $path === '' || $path === '0') {
            return response()->json([
                'error' => [
                    'type' => 'invalid_request',
                    'message' => 'Missing path parameter.',
                ],
            ], 400);
        }

        if (! is_string($disk) || ! $this->isAllowedDisk($disk)) {
            return response()->json([
                'error' => [
                    'type' => 'invalid_request',
                    'message' => 'Invalid disk parameter.',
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

        try {
            $content = $this->handle($path, $disk);
        } catch (Throwable $e) {
            report($e);
            $content = null;
        }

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
            'Cache-Control' => 'no-store',
        ]);
    }

    private function isAllowedDisk(string $disk): bool
    {
        $allowed = ['local', 'public'];

        foreach (['artifact_disk', 'private_artifact_disk'] as $key) {
            $configured = config("envai.images.{$key}");

            if (is_string($configured) && $configured !== '') {
                $allowed[] = $configured;
            }
        }

        return in_array($disk, $allowed, true);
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
