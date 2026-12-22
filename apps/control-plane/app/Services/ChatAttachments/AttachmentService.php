<?php

declare(strict_types=1);

namespace App\Services\ChatAttachments;

use App\Jobs\Wiki\ConvertWikiSource;
use App\Models\Chat;
use App\Models\ChatAttachment;
use App\Models\FileConversionAttempt;
use App\Models\FileConversionJob;
use App\Services\Tenancy\ProjectAccess;
use App\Services\Tenancy\ProjectContext;
use App\Services\Tenancy\TenantMutationGuard;
use App\Services\Wiki\Conversion\ConversionAttempts;
use App\Services\Wiki\Conversion\ConversionClaims;
use App\Services\Wiki\Conversion\ConversionException;
use App\Services\Wiki\Conversion\ConversionOwner;
use App\Services\Wiki\Conversion\ConversionSpool;
use App\Services\Wiki\Conversion\SourceFormatInspector;
use App\Services\Wiki\RawObjectStore;
use App\Services\Wiki\UsageRecorder;
use App\Services\Wiki\WikiException;
use App\Services\Wiki\WikiOrigin;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Log;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;

final class AttachmentService
{
    private const NATIVE_FORMATS = ['md', 'txt', 'csv', 'pdf', 'mp3', 'mp4'];

    public function accept(Chat $chat, UploadedFile $file, string $key, ProjectContext $context, string $mode = 'native'): ChatAttachment
    {
        if (! in_array($mode, ['native', 'protected_text'], true)) {
            throw new WikiException('invalid_upload_mode', 422);
        }
        $protectedOcr = (bool) config('chat_attachments.protected_ocr_enabled');
        if ($mode === 'protected_text' && ($protectedOcr || ! config('chat_attachments.protected_text_enabled'))) {
            throw new WikiException('chat_attachments_unavailable', 426);
        }
        $origin = WikiOrigin::fromContext($context);
        if ($origin->projectId !== $chat->project_id) {
            throw new WikiException('forbidden_scope', 403);
        }
        try {
            app(ProjectAccess::class)->activeKey($origin->projectId, $origin->apiKeyId);
        } catch (\Throwable) {
            throw new WikiException('forbidden_scope', 403);
        }
        $path = $file->getRealPath();
        if (! $file->isValid() || $path === false) {
            throw new WikiException('invalid_upload', 422);
        }
        $bytes = filesize($path);
        $limit = min((int) config('chat_attachments.max_upload_bytes'), (int) config('chat_attachments.max_original_bytes'));
        if ($bytes === false || $bytes > $limit) {
            throw new WikiException('upload_too_large', 413);
        }
        if ($mode === 'protected_text' && $bytes > (int) config('chat_attachments.max_protected_bytes')) {
            throw new WikiException('upload_too_large', 413);
        }
        try {
            $format = app(SourceFormatInspector::class)->inspect($path, $file->getClientOriginalName());
        } catch (ConversionException $error) {
            $errorCode = $error->reason === 'unsupported_source_format' ? 'unsupported_native_format' : $error->reason;
            throw new WikiException($errorCode, 422);
        }
        $protectedOcrUploadAllowed = $protectedOcr && in_array($format['format'], ['docx', 'xlsx'], true);
        if (! in_array($format['format'], self::NATIVE_FORMATS, true) && ! $protectedOcrUploadAllowed) {
            throw new WikiException('unsupported_native_format', 422);
        }
        if ($mode === 'protected_text') {
            if ($format['format'] !== 'pdf') {
                throw new WikiException('protected_text_requires_pdf', 422);
            }
            app(ProtectedPdfInspector::class)->inspect($path);
        }
        if ($mode === 'native' && config('chat_attachments.direct_text_enabled') && isset(DirectTextInspector::DIRECT_FORMATS[$format['format']])) {
            if ($bytes > DirectTextInspector::MAX_RAW_BYTES) {
                throw new WikiException('attachment_direct_text_invalid', 422);
            }
            $contents = file_get_contents($path);
            if ($contents === false) {
                throw new WikiException('invalid_upload', 422);
            }
            app(DirectTextInspector::class)->validate($contents);
        }
        $name = basename(str_replace('\\', '/', $file->getClientOriginalName()));
        $sha = hash_file('sha256', $path);
        $hash = hash('sha256', json_encode([$name, $bytes, $sha, $format['format'], $mode], JSON_THROW_ON_ERROR));
        $legacyHash = hash('sha256', json_encode([$name, $bytes, $sha, $format['format']], JSON_THROW_ON_ERROR));
        $source = DB::transaction(function () use ($chat, $origin, $key, $format, $name, $bytes, $sha, $hash, $legacyHash, $mode): ChatAttachment {
            $guard = app(TenantMutationGuard::class);
            $guard->lockProject($origin->projectId);
            app(ProjectAccess::class)->activeKey($origin->projectId, $origin->apiKeyId);
            $guard->lockApiKey($origin->projectId, $origin->apiKeyId);
            $guard->lockWorkspace($origin->projectId, $chat->workspace_id);
            $guard->lockChat($origin->projectId, $chat->workspace_id, $chat->id);
            $chat->newQuery()->whereKey($chat->id)->where('project_id', $origin->projectId)->lockForUpdate()->firstOrFail();
            $existing = ChatAttachment::query()->where('project_id', $origin->projectId)->where('chat_id', $chat->id)->where('idempotency_key', $key)->first();
            if ($existing !== null) {
                $legacyReplay = $mode === 'native' && ($existing->mode ?? 'native') === 'native' && ($existing->mode === null || ! hash_equals($hash, $existing->payload_hash)) && hash_equals($legacyHash, $existing->payload_hash);
                if (! hash_equals($hash, $existing->payload_hash) && ! $legacyReplay) {
                    throw new WikiException('idempotency_conflict');
                }
                if (($existing->mode ?? 'native') !== $mode) {
                    throw new WikiException('idempotency_conflict');
                }

                return $existing;
            }
            $id = 'catt_'.Str::ulid();
            $metadata = ['format' => $format['format'], 'native_original' => true, 'mime_type' => $format['mime_type']];

            return ChatAttachment::query()->create([
                'id' => $id,
                'workspace_id' => $chat->workspace_id,
                'project_id' => $origin->projectId,
                'api_key_id' => $origin->apiKeyId,
                'created_by_user_id' => $origin->actorUserId,
                'chat_id' => $chat->id,
                'idempotency_key' => $key,
                'payload_hash' => $hash,
                'original_name' => $name,
                'mime_type' => $format['mime_type'],
                'mode' => $mode,
                'byte_size' => $bytes,
                'original_sha256' => $sha,
                'storage_disk' => config('chat_attachments.disk'),
                'storage_key' => 'chat-attachments/'.$origin->projectId.'/'.$chat->workspace_id.'/'.$chat->id.'/'.$id.'/original',
                'expires_at' => now()->addHours((int) config('chat_attachments.draft_retention_hours')),
                'conversion_status' => $mode === 'protected_text' ? 'completed' : 'not_required',
                'metadata' => $metadata,
            ]);
        });
        if ($source->lifecycle !== 'staging') {
            return $source;
        }

        return DB::transaction(function () use ($source, $path, $sha, $bytes): ChatAttachment {
            ConversionOwner::lock($source);
            $current = ChatAttachment::query()->lockForUpdate()->findOrFail($source->id);
            if ($current->lifecycle !== 'staging') {
                return $current;
            }
            $stored = app(RawObjectStore::class)->store($current->storage_disk, $current->storage_key, $path, $sha, $bytes, $current->mime_type);
            $current->update(['lifecycle' => 'ready', 'conversion_status' => ($current->mode ?? null) === 'protected_text' ? 'completed' : 'not_required', 'storage_version_id' => $stored['version_id']]);

            return $current;
        });
    }

    public function describe(ChatAttachment $source): array
    {
        $protected = ($source->mode ?? null) === 'protected_text';
        $job = FileConversionJob::query()->where('chat_attachment_id', $source->id)->first();
        $retryable = ! $protected && $job !== null && $job->status === 'failed' && $job->next_retry_at === null && $source->withdrawn_at === null && $source->expires_at->isFuture() && ! in_array($job->error_code, ['source_mime_mismatch', 'unsupported_source_format', 'pdf_password_required'], true);

        if ($retryable) {
            $attempt = app(ConversionAttempts::class)->latest($job);
            $retryable = $attempt === null || $attempt->status === 'failed' || $attempt->callback_storage_key !== null && in_array($attempt->status, ['result_received', 'completed'], true);
        }
        $recoverable = ! $protected && $job !== null && $job->next_retry_at !== null && in_array($job->status, ['running', 'outcome_unknown', 'failed'], true) && ! ($job->metadata['technical_retry_exhausted'] ?? false) && $source->conversion_status !== 'completed' && $source->withdrawn_at === null && ! in_array($source->lifecycle, ['deleting', 'deleted'], true) && $source->expires_at->isFuture();
        $errorCode = $protected ? null : (in_array($source->conversion_status, ['completed', 'not_required'], true) ? null : $job?->error_code);
        if ($errorCode !== null && ! preg_match('/^[a-z][a-z0-9_]{0,119}$/D', $errorCode)) {
            $errorCode = 'conversion_failed';
        }
        $derived = $protected ? null : (isset($source->metadata['derived']) ? array_intersect_key($source->metadata['derived'], array_flip(['sha256', 'bytes', 'conversion'])) : null);

        $described = ['attachment_id' => $source->id, 'workspace_id' => $source->workspace_id, 'chat_id' => $source->chat_id, 'original_name' => $source->original_name, 'mime_type' => $source->mime_type, 'byte_size' => $source->byte_size, 'lifecycle' => $source->lifecycle, 'revision' => $source->source_revision, 'conversion' => ['status' => $source->conversion_status, 'error_code' => $errorCode, 'retryable' => $retryable, 'recoverable' => $recoverable, 'next_retry_at' => $recoverable ? $job->next_retry_at->toISOString() : null], 'derived' => $derived, 'expires_at' => $source->expires_at->toISOString(), 'attached_at' => $source->attached_at?->toISOString(), 'usage_cost' => app(UsageRecorder::class)->projectUploads($source->metadata['usage_scope_ids'] ?? [$source->id])];
        if ($protected) {
            $described['mode'] = 'protected_text';
        }

        return $described;
    }

    public function retry(ChatAttachment $source, string $idempotencyKey, ProjectContext $context): ChatAttachment
    {
        if ($context->projectIdOrNull() !== $source->project_id) {
            throw new WikiException('forbidden_scope', 403);
        }
        if ($source->api_key_id === null) {
            throw new WikiException('missing_provenance', 403);
        }
        try {
            app(ProjectAccess::class)->activeKey($source->project_id, $source->api_key_id);
        } catch (\Throwable) {
            throw new WikiException('forbidden_scope', 403);
        }

        return DB::transaction(function () use ($source, $idempotencyKey): ChatAttachment {
            ConversionOwner::lock($source);
            $current = ChatAttachment::query()->lockForUpdate()->findOrFail($source->id);
            if (($current->mode ?? null) === 'protected_text') {
                throw new WikiException('attachment_retry_not_permitted');
            }
            if ($current->conversion_status === 'not_required') {
                throw new WikiException('attachment_retry_not_permitted');
            }
            $job = FileConversionJob::query()->where('chat_attachment_id', $source->id)->lockForUpdate()->firstOrFail();
            if (isset($current->metadata['retries'][$idempotencyKey])) {
                return $current;
            }
            if (! $this->describe($current)['conversion']['retryable']) {
                throw new WikiException('attachment_retry_not_permitted');
            }
            $attempt = app(ConversionAttempts::class)->latest($job);
            $reuse = $attempt !== null && $attempt->callback_storage_key !== null && in_array($attempt->status, ['result_received', 'completed'], true);
            $metadata = $current->metadata;
            if ($reuse) {
                $scopeId = ConversionOwner::scopeId($current);
            } else {
                $scopeId = 'ucycle_'.Str::ulid();
                $origin = WikiOrigin::fromSource($current);
                app(UsageRecorder::class)->openScope(['project_id' => $origin->projectId, 'api_key_id' => $origin->apiKeyId, 'actor_user_id' => $origin->actorUserId, 'workspace_id' => $current->workspace_id, 'chat_id' => $current->chat_id, 'origin_type' => 'upload', 'origin_id' => $scopeId]);
                $metadata['usage_scope_ids'] = [...($metadata['usage_scope_ids'] ?? [$current->id]), $scopeId];
                $metadata['current_usage_scope'] = $scopeId;
            }
            $metadata['retries'][$idempotencyKey] = $scopeId;
            $current->update(['conversion_status' => 'queued', 'metadata' => $metadata]);
            $job->update(['status' => 'queued', 'active_attempt_id' => $reuse ? $attempt->id : null, 'error_code' => null, 'claim_token' => null, 'lease_expires_at' => null, 'next_retry_at' => null, 'metadata' => $reuse ? [] : ['new_attempt' => true]]);
            ConvertWikiSource::dispatchDurably($job->id);

            return $current;
        });
    }

    public function remove(ChatAttachment $source): ChatAttachment
    {
        DB::transaction(function () use ($source): void {
            ConversionOwner::lock($source);
            $current = ChatAttachment::query()->lockForUpdate()->findOrFail($source->id);
            if ($current->lifecycle !== 'deleted') {
                $current->update(['lifecycle' => 'deleting', 'withdrawn_at' => $current->withdrawn_at ?? now()]);
            }
        });
        try {
            $this->cleanup($source->fresh());
        } catch (ConversionException $error) {
            if ($error->reason !== 'conversion_spool_cleanup_pending' || ! $error->recoverable) {
                throw $error;
            }
            Log::warning('attachment_cleanup_pending', ['attachment_id' => $source->id, 'error_code' => $error->reason]);
        } catch (WikiException $error) {
            if (! in_array($error->errorCode, ['original_storage_unavailable', 'original_delete_unconfirmed'], true)) {
                throw $error;
            }
            Log::warning('attachment_cleanup_pending', ['attachment_id' => $source->id, 'error_code' => $error->errorCode]);
        }

        return $source->fresh();
    }

    public function cleanup(ChatAttachment $source): void
    {
        $this->purgeSource($source, false);
    }

    public function purge(ChatAttachment $source): void
    {
        $this->purgeSource($source, true);
    }

    private function purgeSource(ChatAttachment $source, bool $allowDeletedParent): void
    {
        DB::transaction(function () use ($source, $allowDeletedParent): void {
            ConversionOwner::lock($source, $allowDeletedParent);
            $source = $source->newQuery()->lockForUpdate()->findOrFail($source->id);
            $job = FileConversionJob::query()->where('chat_attachment_id', $source->id)->lockForUpdate()->first();
            if ($job?->claim_token !== null && $job->lease_expires_at?->gt(app(ConversionClaims::class)->databaseNow())) {
                return;
            }
            $objects = [$source->storage_key => $source->storage_version_id, ...($source->metadata['prepared_objects'] ?? [])];
            if (isset($source->metadata['derived'])) {
                $objects[$source->metadata['derived']['key']] = $source->metadata['derived']['version_id'];
            }
            $prefix = 'chat-attachments/'.$source->project_id.'/'.$source->workspace_id.'/'.$source->chat_id.'/'.$source->id;
            foreach ([...app(RawObjectStore::class)->objects($source->storage_disk, $prefix), ...app(RawObjectStore::class)->objects($source->storage_disk, 'conversion-prepared/'.$source->workspace_id.'/'.$source->id)] as $object) {
                app(RawObjectStore::class)->delete($source->storage_disk, $object['key'], $object['version_id']);
            }
            foreach ($objects as $key => $version) {
                app(RawObjectStore::class)->delete($source->storage_disk, $key, $version);
            }
            foreach (FileConversionAttempt::query()->where('conversion_job_id', $job?->id)->get() as $attempt) {
                app(ConversionSpool::class)->remove($source, $attempt);
            }
            $source->update(['lifecycle' => 'deleted', 'deleted_at' => now()]);
            if ($job !== null) {
                $job->update(['status' => 'withdrawn', 'claim_token' => null, 'lease_expires_at' => null, 'metadata' => [...$job->metadata, 'withdrawn_output_deleted' => true]]);
                app(ConversionAttempts::class)->cancelUnsubmitted($job);
                app(UsageRecorder::class)->closeScope('upload', ConversionOwner::scopeId($source));
            }
        });
    }

    public function read(ChatAttachment $source, string $kind): array
    {
        if ($source->withdrawn_at !== null || $source->expires_at->isPast() || $source->lifecycle === 'staging') {
            throw new WikiException('attachment_unavailable', 404);
        }
        if (($source->mode ?? null) === 'protected_text' && $kind !== 'original') {
            throw new WikiException('attachment_not_ready');
        }
        $object = $kind === 'original' ? ['key' => $source->storage_key, 'version_id' => $source->storage_version_id, 'sha256' => $source->original_sha256, 'bytes' => $source->byte_size] : ($source->metadata['derived'] ?? null);
        if ($object === null) {
            throw new WikiException('attachment_not_ready');
        }
        app(RawObjectStore::class)->verify($source->storage_disk, $object['key'], $object['version_id'], $object['sha256'], $object['bytes']);
        $disk = Storage::disk($source->storage_disk);
        $stream = $object['version_id'] !== null ? $disk->getClient()->getObject(['Bucket' => $disk->getConfig()['bucket'], 'Key' => $disk->path($object['key']), 'VersionId' => $object['version_id']])['Body']->detach() : $disk->readStream($object['key']);
        if (! is_resource($stream)) {
            throw new WikiException('attachment_storage_unavailable', 503);
        }

        return ['stream' => $stream, 'bytes' => $object['bytes'], 'sha256' => $object['sha256']];
    }
}
