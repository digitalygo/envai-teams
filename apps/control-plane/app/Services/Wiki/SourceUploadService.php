<?php

declare(strict_types=1);

namespace App\Services\Wiki;

use App\Jobs\Wiki\ConvertWikiSource;
use App\Models\FileConversionJob;
use App\Models\WikiSource;
use App\Models\WikiUploadIntent;
use App\Models\Workspace;
use App\Services\Tenancy\ProjectAccess;
use App\Services\Tenancy\ProjectContext;
use App\Services\Tenancy\TenantMutationGuard;
use App\Services\Wiki\Conversion\ConversionException;
use App\Services\Wiki\Conversion\SourceFormatInspector;
use App\Services\Wiki\Conversion\SourceUploadLimits;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

final class SourceUploadService
{
    public function __construct(private RawObjectStore $objects, private WikiState $state) {}

    public function accept(Workspace $workspace, UploadedFile $file, string $idempotencyKey, ProjectContext $context, string $processing = 'convert'): WikiSource
    {
        $origin = WikiOrigin::fromContext($context);
        if ($origin->projectId !== $workspace->project_id) {
            throw new WikiException('forbidden_scope', 403);
        }
        try {
            app(ProjectAccess::class)->activeKey($origin->projectId, $origin->apiKeyId);
        } catch (\Throwable) {
            throw new WikiException('forbidden_scope', 403);
        }
        if (! in_array($processing, ['convert', 'original'], true)) {
            throw new WikiException('invalid_processing', 422);
        }
        $path = $file->getRealPath();
        if (! $file->isValid() || $path === false) {
            throw new WikiException('invalid_upload', 422);
        }
        $bytes = filesize($path);
        $extension = pathinfo($file->getClientOriginalName(), PATHINFO_EXTENSION);
        if ($bytes === false || $bytes > SourceUploadLimits::bytes($extension, $processing === 'convert')) {
            throw new WikiException('upload_too_large', 413);
        }
        try {
            $format = app(SourceFormatInspector::class)->inspect($path, $file->getClientOriginalName());
        } catch (ConversionException $error) {
            throw new WikiException($error->reason, 422);
        }
        $extension = $format['format'];
        $mime = $format['mime_type'];
        $sha256 = hash_file('sha256', $path);
        if (! is_string($sha256)) {
            throw new WikiException('upload_unreadable', 422);
        }
        $name = basename(str_replace('\\', '/', $file->getClientOriginalName()));
        $payload = [$name, $mime, $bytes, $sha256, $extension];
        if ($processing === 'original') {
            $payload[] = $processing;
        }
        $hash = hash('sha256', json_encode($payload, JSON_THROW_ON_ERROR));
        $intent = DB::transaction(function () use ($workspace, $origin, $idempotencyKey, $hash, $sha256, $bytes, $name, $mime, $extension, $format, $processing): WikiUploadIntent {
            $this->state->lock($workspace->id);
            app(ProjectAccess::class)->activeKey($origin->projectId, $origin->apiKeyId);
            app(TenantMutationGuard::class)->lockApiKey($origin->projectId, $origin->apiKeyId);
            $existing = WikiUploadIntent::query()->where('workspace_id', $workspace->id)->where('idempotency_key', $idempotencyKey)->first();
            if ($existing !== null) {
                if (! hash_equals($existing->payload_hash, $hash)) {
                    throw new WikiException('idempotency_conflict');
                }

                return $existing;
            }
            $fileId = 'wsrc_'.Str::ulid();
            $storageDisk = config('wiki.source_disk', 's3');
            $storageKey = 'wiki-originals/'.$origin->projectId.'/'.$workspace->id.'/'.$fileId.'/original';
            $intent = WikiUploadIntent::query()->create([
                'workspace_id' => $workspace->id,
                'created_by_user_id' => $origin->actorUserId,
                'idempotency_key' => $idempotencyKey,
                'payload_hash' => $hash,
                'file_id' => $fileId,
                'storage_disk' => $storageDisk,
                'storage_key' => $storageKey,
                'original_sha256' => $sha256,
                'byte_size' => $bytes,
                'original_name' => $name,
                'mime_type' => $mime,
                'converter' => $format['converter'],
                'converter_version' => $format['converter_version'],
                'format' => $extension,
                'processing' => $processing,
            ]);
            WikiSource::query()->create([
                'id' => $fileId,
                'workspace_id' => $workspace->id,
                'project_id' => $origin->projectId,
                'api_key_id' => $origin->apiKeyId,
                'created_by_user_id' => $origin->actorUserId,
                'original_name' => $name,
                'mime_type' => $mime,
                'byte_size' => $bytes,
                'original_sha256' => $sha256,
                'storage_disk' => $storageDisk,
                'storage_key' => $storageKey,
                'canonical_raw_path' => 'raw/'.$fileId.'.md',
                'conversion_status' => $processing === 'original' ? 'not_required' : 'queued',
                'indexing_status' => $processing === 'original' ? 'pending' : 'pending_conversion',
                'metadata' => $processing === 'original' ? ['format' => $extension, 'processing' => 'original'] : ['format' => $extension],
            ]);
            if ($processing === 'convert') {
                app(UsageRecorder::class)->openScope(['project_id' => $origin->projectId, 'api_key_id' => $origin->apiKeyId, 'actor_user_id' => $origin->actorUserId, 'workspace_id' => $workspace->id, 'origin_type' => 'upload', 'origin_id' => $fileId]);
            }

            return $intent;
        });
        if ($intent->status === 'accepted') {
            return WikiSource::query()->findOrFail($intent->file_id);
        }
        $stored = $this->objects->store($intent->storage_disk, $intent->storage_key, $path, $sha256, $bytes, $mime);

        return $this->complete($intent, $stored['version_id']);
    }

    public function recover(WikiUploadIntent $intent): WikiSource
    {
        $source = WikiSource::query()->whereKey($intent->file_id)->firstOrFail();
        if ($source->withdrawn_at !== null || in_array($source->lifecycle, ['outbox', 'deleting', 'deleted'], true)) {
            throw new WikiException('source_withdrawn');
        }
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
            $source = WikiSource::query()->lockForUpdate()->findOrFail($intent->file_id);
            $source->update(['storage_version_id' => $version]);
            if ($source->withdrawn_at !== null || in_array($source->lifecycle, ['outbox', 'deleting', 'deleted'], true)) {
                $intent->update(['status' => 'accepted']);

                return $source;
            }
            if ($intent->processing === 'original') {
                $source->update([
                    'lifecycle' => 'inbox',
                    'conversion_status' => 'not_required',
                    'indexing_status' => 'pending',
                    'metadata' => [...$source->metadata, 'processing' => 'original'],
                ]);
                $intent->update(['status' => 'accepted']);

                return $source;
            }
            $job = FileConversionJob::query()->firstOrCreate(
                ['file_id' => $source->id],
                ['converter' => $intent->converter, 'converter_version' => $intent->converter_version, 'mutation_id' => 'wmut_'.Str::ulid()],
            );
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
