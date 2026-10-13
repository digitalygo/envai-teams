<?php

declare(strict_types=1);

namespace App\Actions\v1\Wiki;

use App\Http\Requests\v1\Wiki\DownloadSourceWikiRequest;
use App\Models\WikiSource;
use App\Models\Workspace;
use App\Services\Wiki\WikiException;
use Illuminate\Support\Facades\Storage;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpFoundation\StreamedResponse;

final class DownloadSourceWikiAction
{
    use AsAction;

    public function asController(DownloadSourceWikiRequest $request, Workspace $workspace, string $file_id): StreamedResponse
    {
        $source = WikiSource::query()->where('workspace_id', $workspace->id)->whereKey($file_id)->firstOrFail();
        if ($source->lifecycle !== 'raw' || $source->withdrawn_at !== null) {
            throw new WikiException('source_unavailable', 404);
        }
        $disk = Storage::disk($source->storage_disk);
        if (method_exists($disk, 'getClient')) {
            $args = ['Bucket' => config('filesystems.disks.'.$source->storage_disk.'.bucket'), 'Key' => $source->storage_key];
            if ($source->storage_version_id !== null) {
                $args['VersionId'] = $source->storage_version_id;
            }
            $body = $disk->getClient()->getObject($args)['Body'];
            $stream = $body->detach();
        } else {
            $stream = $disk->readStream($source->storage_key);
        }
        if (! is_resource($stream)) {
            throw new WikiException('original_storage_unavailable', 503);
        }

        try {
            $this->assertReadable($source->id, $workspace->id);
        } catch (\Throwable $error) {
            fclose($stream);
            throw $error;
        }

        return response()->streamDownload(function () use ($stream, $source, $workspace): void {
            try {
                while (! feof($stream)) {
                    $this->assertReadable($source->id, $workspace->id);
                    $chunk = fread($stream, 65_536);
                    if ($chunk === false) {
                        throw new WikiException('original_storage_unavailable', 503);
                    }
                    $this->assertReadable($source->id, $workspace->id);
                    echo $chunk;
                }
            } finally {
                fclose($stream);
            }
        }, $source->original_name, ['Content-Type' => $source->mime_type, 'Content-Length' => (string) $source->byte_size, 'Cache-Control' => 'private, no-store', 'X-Content-Type-Options' => 'nosniff']);
    }

    private function assertReadable(string $fileId, string $workspaceId): void
    {
        if (! WikiSource::query()->whereKey($fileId)->where('workspace_id', $workspaceId)->where('lifecycle', 'raw')->whereNull('withdrawn_at')->exists()) {
            throw new WikiException('source_unavailable', 404);
        }
    }
}
