<?php

declare(strict_types=1);

namespace App\Services\Wiki;

use App\Jobs\Wiki\ConvertWikiSource;
use App\Models\AiUsageScope;
use App\Models\FileConversionJob;
use App\Models\WikiSource;
use App\Models\WikiUploadIntent;
use App\Models\Workspace;
use App\Services\Wiki\Conversion\ConversionException;
use App\Services\Wiki\Conversion\SourceFormatInspector;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

final class SourceUploadService
{
    public function __construct(private RawObjectStore $objects, private WikiState $state) {}

    public function accept(Workspace $workspace, UploadedFile $file, string $idempotencyKey, string $processing = 'convert'): WikiSource
    {
        if (! in_array($processing, ['convert', 'original'], true)) {
            throw new WikiException('invalid_processing', 422);
        }
        $path = $file->getRealPath();
        if (! $file->isValid() || $path === false) {
            throw new WikiException('invalid_upload', 422);
        }
        $bytes = filesize($path);
        if ($bytes === false || $bytes > (int) config('wiki.max_upload_bytes', 1_000_000_000)) {
            throw new WikiException('upload_too_large', 413);
        }
        try {
            $format = app(SourceFormatInspector::class)->inspect($path, $file->getClientOriginalName());
        } catch (ConversionException $e) {
            throw new WikiException($e->reason, 422);
        }
        $extension = $format['format'];
        $mime = $format['mime_type'];
        $sha256 = hash_file('sha256', $path);
        if (! is_string($sha256)) {
            throw new WikiException('upload_unreadable', 422);
        }
        $name = basename(str_replace('\\', '/', $file->getClientOriginalName()));
        $hash = hash('sha256', json_encode($processing === 'original' ? [$name, $mime, $bytes, $sha256, $extension, $processing] : [$name, $mime, $bytes, $sha256, $extension], JSON_THROW_ON_ERROR));
        $intent = DB::transaction(function () use ($workspace, $idempotencyKey, $hash, $sha256, $bytes, $name, $mime, $extension, $format, $processing): WikiUploadIntent {
            $this->state->lock($workspace->id);
            $existing = WikiUploadIntent::query()->where('workspace_id', $workspace->id)->where('idempotency_key', $idempotencyKey)->first();
            if ($existing !== null) {
                if (! hash_equals($existing->payload_hash, $hash)) {
                    throw new WikiException('idempotency_conflict');
                }

                return $existing;
            }
            $fileId = 'wsrc_'.Str::ulid();

            return WikiUploadIntent::query()->create(['workspace_id' => $workspace->id, 'user_id' => $workspace->user_id, 'idempotency_key' => $idempotencyKey, 'payload_hash' => $hash, 'file_id' => $fileId, 'storage_disk' => config('wiki.source_disk', 's3'), 'storage_key' => 'wiki-originals/'.$workspace->user_id.'/'.$workspace->id.'/'.$fileId.'/original', 'original_sha256' => $sha256, 'byte_size' => $bytes, 'original_name' => $name, 'mime_type' => $mime, 'converter' => $format['converter'], 'converter_version' => $format['converter_version'], 'format' => $extension, 'processing' => $processing]);
        });
        if ($intent->status === 'accepted') {
            return WikiSource::query()->findOrFail($intent->file_id);
        }
        $stored = $this->objects->store($intent->storage_disk, $intent->storage_key, $path, $sha256, $bytes, $mime);

        return $this->complete($intent, $stored['version_id']);
    }

    public function recover(WikiUploadIntent $intent): WikiSource
    {
        $stored = $this->objects->verify($intent->storage_disk, $intent->storage_key, null, $intent->original_sha256, $intent->byte_size);

        return $this->complete($intent, $stored['version_id']);
    }

    private function complete(WikiUploadIntent $intent, ?string $version): WikiSource
    {
        return DB::transaction(function () use ($intent, $version): WikiSource {
            $this->state->lock($intent->workspace_id);
            $intent = WikiUploadIntent::query()->lockForUpdate()->findOrFail($intent->id);
            if ($intent->status === 'accepted') {
                return WikiSource::query()->findOrFail($intent->file_id);
            }
            if ($intent->processing === 'original') {
                $source = WikiSource::query()->create(['id' => $intent->file_id, 'workspace_id' => $intent->workspace_id, 'user_id' => $intent->user_id, 'original_name' => $intent->original_name, 'mime_type' => $intent->mime_type, 'byte_size' => $intent->byte_size, 'original_sha256' => $intent->original_sha256, 'storage_disk' => $intent->storage_disk, 'storage_key' => $intent->storage_key, 'storage_version_id' => $version, 'lifecycle' => 'inbox', 'conversion_status' => 'not_required', 'indexing_status' => 'pending', 'canonical_raw_path' => 'raw/'.$intent->file_id.'.md', 'metadata' => ['format' => $intent->format, 'processing' => 'original']]);
                $intent->update(['status' => 'accepted']);

                return $source;
            }
            $source = WikiSource::query()->create(['id' => $intent->file_id, 'workspace_id' => $intent->workspace_id, 'user_id' => $intent->user_id, 'original_name' => $intent->original_name, 'mime_type' => $intent->mime_type, 'byte_size' => $intent->byte_size, 'original_sha256' => $intent->original_sha256, 'storage_disk' => $intent->storage_disk, 'storage_key' => $intent->storage_key, 'storage_version_id' => $version, 'canonical_raw_path' => 'raw/'.$intent->file_id.'.md', 'metadata' => ['format' => $intent->format]]);
            $job = FileConversionJob::query()->create(['file_id' => $source->id, 'converter' => $intent->converter, 'converter_version' => $intent->converter_version, 'mutation_id' => 'wmut_'.Str::ulid()]);
            AiUsageScope::query()->create(['user_id' => $source->user_id, 'workspace_id' => $source->workspace_id, 'origin_type' => 'upload', 'origin_id' => $source->id]);
            $intent->update(['status' => 'accepted']);
            DB::afterCommit(function () use ($job): void {
                try {
                    ConvertWikiSource::dispatchDurably($job->id);
                } catch (\Throwable) {
                }
            });

            return $source;
        });
    }
}
