<?php

declare(strict_types=1);

namespace App\Actions\v1\Artifact;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Lifecycle\GenerationRetentionGuard;
use App\Services\AI\Lifecycle\ImageStorageDiskResolver;
use App\Services\Media\Data\EncryptedObject;
use App\Services\Media\Data\MediaEncryptionEnvelope;
use App\Services\Media\ManagedMediaObjectKey;
use App\Services\Media\MediaEncryptionService;
use App\Services\Media\StagedUploadService;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Http\Response;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Facades\URL;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpFoundation\ResponseHeaderBag;
use Throwable;

final class Download
{
    use AsAction;

    public function handle(string $generationId, string $artifactId): ?array
    {
        $guard = app(GenerationRetentionGuard::class);

        if ($guard->activeRequest($generationId) === null) {
            return null;
        }

        $request = ImageGenerationRequestRecord::query()
            ->whereKey($generationId)
            ->whereHas('project', fn ($query) => $query->whereHas('company'))
            ->first();

        if ($request === null) {
            return null;
        }

        try {
            $files = $request->result_files;
        } catch (Throwable) {
            return null;
        }

        if (! is_array($files)) {
            return null;
        }

        $descriptor = null;

        foreach ($files as $file) {
            if (is_array($file) && ($file['artifact_id'] ?? null) === $artifactId) {
                $descriptor = $file;

                break;
            }
        }

        if ($descriptor === null) {
            return null;
        }

        $disk = $descriptor['disk'] ?? null;
        $objectKey = $descriptor['object_key'] ?? null;

        if (! is_string($disk) || $disk === '' || ! is_string($objectKey) || $objectKey === '') {
            return null;
        }

        try {
            if ($disk !== app(ImageStorageDiskResolver::class)->disk()) {
                return null;
            }
        } catch (Throwable) {
            return null;
        }

        if (! ManagedMediaObjectKey::isManaged($objectKey)) {
            return null;
        }

        $envelope = $descriptor['envelope'] ?? null;
        $wrappedKey = $descriptor['wrapped_key'] ?? null;
        $encrypted = is_array($envelope) && is_string($wrappedKey) && $wrappedKey !== '';

        if (config('envai.media.encryption_enabled') === true && ! $encrypted) {
            return null;
        }

        try {
            $ciphertext = Storage::disk($disk)->get($objectKey);
        } catch (Throwable) {
            return null;
        }

        if (! is_string($ciphertext)) {
            return null;
        }

        if ($guard->activeRequest($generationId) === null) {
            return null;
        }

        try {
            if ($encrypted) {
                $cipher = app(MediaEncryptionService::class);
                $generationKey = app(StagedUploadService::class)->getGenerationKey($generationId);
                $dataKey = $cipher->unwrapDataKey($wrappedKey, $generationKey, $generationId, $objectKey);
                $content = $cipher->decryptObject(
                    new EncryptedObject($ciphertext, MediaEncryptionEnvelope::fromArray($envelope)),
                    $dataKey,
                    $generationId,
                    $objectKey,
                );
            } else {
                $content = $ciphertext;
            }
        } catch (Throwable) {
            return null;
        }

        if ($guard->activeRequest($generationId) === null) {
            return null;
        }

        $mime = $descriptor['mime_type'] ?? null;

        if ($guard->activeRequest($generationId) === null) {
            return null;
        }

        return [
            'content' => $content,
            'mime' => is_string($mime) && $mime !== '' ? $mime : 'application/octet-stream',
            'filename' => $artifactId,
        ];
    }

    public function asController(Request $request): Response|JsonResponse
    {
        if (! URL::hasCorrectSignature($request, false)) {
            return response()->json([
                'error' => [
                    'type' => 'access_denied',
                    'message' => 'Invalid signature.',
                ],
            ], 403);
        }

        if (! URL::signatureHasNotExpired($request)) {
            return $this->notFound();
        }

        $generationId = $request->query('generation');
        $artifactId = $request->query('artifact');

        if (! is_string($generationId) || preg_match('/^igr_[0-9A-Za-z]{26}$/', $generationId) !== 1) {
            return $this->notFound();
        }

        if (! is_string($artifactId) || preg_match('/^art_[0-9A-Za-z]{26}$/', $artifactId) !== 1) {
            return $this->notFound();
        }

        try {
            $artifact = $this->handle($generationId, $artifactId);
        } catch (Throwable) {
            $artifact = null;
        }

        if ($artifact === null) {
            return $this->notFound();
        }

        if (app(GenerationRetentionGuard::class)->activeRequest($generationId) === null) {
            return $this->notFound();
        }

        if (config('envai.media.encryption_enabled') === true) {
            try {
                app(StagedUploadService::class)->getGenerationKey($generationId);
            } catch (Throwable) {
                return $this->notFound();
            }
        }

        return response($artifact['content'], 200, [
            'Content-Type' => $artifact['mime'],
            'Content-Disposition' => ResponseHeaderBag::DISPOSITION_ATTACHMENT.'; filename="'.$artifact['filename'].'"',
            'X-Content-Type-Options' => 'nosniff',
            'Content-Security-Policy' => "default-src 'none'; style-src 'unsafe-inline'",
            'Cache-Control' => 'no-store',
        ]);
    }

    private function notFound(): JsonResponse
    {
        return response()->json([
            'error' => [
                'type' => 'not_found',
                'message' => 'Artifact not found.',
            ],
        ], 404);
    }
}
