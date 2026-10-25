<?php

declare(strict_types=1);

namespace App\Services\Wiki;

use App\Models\FileConversionJob;
use App\Models\WikiCategoryEntry;
use App\Models\WikiMutationIntent;
use App\Models\WikiOperationFile;
use App\Models\WikiSource;
use App\Services\Tenancy\WorkspaceContentGuard;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

final class SourceLifecycleService
{
    public function __construct(private WikiState $state, private ManagedFilesystem $filesystem, private RawObjectStore $objects, private WebhookEvents $events, private SourceSummaryService $summaries) {}

    public function resolve(WikiActor $actor, array $arguments): array
    {
        $operation = $actor->operation();
        $fileId = $arguments['file_id'] ?? null;
        if ($fileId === null && $operation !== null) {
            $fileId = WikiOperationFile::query()->where('operation_id', $operation->id)->where('phase', $operation->phase)->where('assigned_path', $arguments['path'] ?? '')->value('file_id');
        }
        $query = WikiSource::query()->where('workspace_id', $actor->workspaceId)->where('project_id', $actor->projectId);
        $source = $fileId !== null ? $query->whereKey($fileId)->firstOrFail() : $query->where('canonical_raw_path', $arguments['path'] ?? '')->firstOrFail();
        $role = $operation?->phase ?? 'retrieval';
        $allowed = $source->lifecycle === 'raw' && $source->withdrawn_at === null;
        if ($role === 'inbox' && in_array($source->lifecycle, ['inbox', 'raw'], true) || $role === 'outbox' && in_array($source->lifecycle, ['outbox', 'deleting'], true)) {
            $actor->assigned($source->id, $role);
            $allowed = true;
        }
        if (! $allowed && $role === 'inbox' && $source->withdrawn_at !== null) {
            throw new WikiException('source_withdrawn');
        }
        if (! $allowed || $source->ffs_handle === null) {
            throw new WikiException('source_unavailable', 404);
        }

        return ['file_id' => $source->id, 'ffs_handle' => $source->ffs_handle, 'ffs_revision' => $source->ffs_revision, 'ffs_checksum' => $source->ffs_checksum, 'path' => ($source->lifecycle === 'deleting' ? 'outbox' : $source->lifecycle).'/'.$source->id.'.md', 'canonical_raw_path' => $source->canonical_raw_path, 'lifecycle' => $source->lifecycle, 'source_revision' => $source->source_revision, 'has_reference' => $this->hasReference($source)];
    }

    public function confirmInbox(WikiActor $actor, string $path): array
    {
        $actor->requireRole('inbox');
        $operation = $actor->operation();
        $assignment = WikiOperationFile::query()->where('operation_id', $operation->id)->where('phase', 'inbox')->where('assigned_path', $path)->first();
        if ($assignment === null) {
            throw new WikiException('file_not_assigned', 403);
        }
        $prepared = $actor->transaction(function () use ($actor, $assignment): array {
            $this->state->lock($actor->workspaceId);
            $actor->assigned($assignment->file_id, 'inbox');
            $source = WikiSource::query()->where('project_id', $actor->projectId)->lockForUpdate()->findOrFail($assignment->file_id);
            if ($source->withdrawn_at !== null || in_array($source->lifecycle, ['outbox', 'deleting', 'deleted'], true)) {
                $assignment->update(['status' => 'withdrawn']);

                return ['result' => $this->result($source, 'withdrawn')];
            }
            if (! $this->hasReference($source)) {
                throw new WikiException('raw_reference_missing');
            }
            if ($source->lifecycle === 'raw') {
                $assignment->update(['status' => 'succeeded']);

                return ['result' => $this->result($source, 'succeeded')];
            }
            if ($source->lifecycle !== 'inbox' || $source->ffs_handle === null) {
                throw new WikiException('source_not_ready');
            }
            $assignment->inbox_mutation_id ??= 'wmut_'.Str::ulid();
            $assignment->save();

            return ['source' => $source, 'payload' => ['mutation_id' => $assignment->inbox_mutation_id, 'operation' => 'move', 'kind' => 'raw', 'handle' => $source->ffs_handle, 'expected_revision' => $source->ffs_revision, 'path' => $source->canonical_raw_path]];
        });
        if (isset($prepared['result'])) {
            return $prepared['result'];
        }
        $receipt = $this->storageMutation($actor, $prepared['source'], $prepared['payload']);

        return $actor->transaction(function () use ($actor, $assignment, $receipt): array {
            $state = $this->state->lock($actor->workspaceId);
            $operation = $actor->operation();
            $source = WikiSource::query()->where('project_id', $actor->projectId)->lockForUpdate()->findOrFail($assignment->file_id);
            if ($receipt['revision'] >= $source->ffs_revision) {
                $source->fill(['ffs_revision' => $receipt['revision'], 'ffs_checksum' => $receipt['checksum']]);
            }
            if ($source->withdrawn_at !== null || in_array($source->lifecycle, ['outbox', 'deleting', 'deleted'], true)) {
                $source->save();
                $assignment->update(['status' => 'withdrawn']);

                return $this->result($source, 'withdrawn');
            }
            if (! $this->hasReference($source)) {
                throw new WikiException('raw_reference_missing');
            }
            if ($source->lifecycle !== 'raw') {
                $source->fill(['lifecycle' => 'raw', 'indexing_status' => 'processed', 'source_revision' => $source->source_revision + 1])->save();
                $this->state->changed($state);
                $this->events->file($operation, $source, 'processed');
            }
            $assignment->update(['status' => 'succeeded']);

            return $this->result($source, 'succeeded');
        });
    }

    public function confirmOutbox(WikiActor $actor, string $fileId): array
    {
        $actor->requireRole('outbox');
        $source = $actor->transaction(function () use ($actor, $fileId): WikiSource {
            $this->state->lock($actor->workspaceId);
            $assignment = $actor->assigned($fileId, 'outbox');
            $source = WikiSource::query()->where('project_id', $actor->projectId)->lockForUpdate()->findOrFail($fileId);
            if ($source->lifecycle === 'deleted') {
                $this->summaries->clearForSource($actor->workspaceId, $fileId);

                return $source;
            }
            if (! in_array($source->lifecycle, ['outbox', 'deleting'], true)) {
                throw new WikiException('source_not_withdrawn');
            }
            if (FileConversionJob::query()->where('file_id', $fileId)->where('status', 'running')->where('lease_expires_at', '>', DB::raw(DB::getDriverName() === 'pgsql' ? 'clock_timestamp()' : 'CURRENT_TIMESTAMP'))->exists()) {
                throw new WikiException('conversion_pending');
            }
            $assignment->update(['cleaning_confirmed_at' => $assignment->cleaning_confirmed_at ?? now()]);
            $source->update(['lifecycle' => 'deleting']);

            return $source;
        });
        if ($source->lifecycle === 'deleted') {
            return $this->result($source, 'succeeded');
        }
        $source = $this->fenceConversion($actor, $source);
        if ($source->original_deleted_at === null) {
            $actor->operation();
            foreach ($this->objects->objects($source->storage_disk, 'conversion-prepared/'.$source->workspace_id.'/'.$source->id) as $object) {
                $this->objects->delete($source->storage_disk, $object['key'], $object['version_id']);
            }
            foreach ($source->metadata['prepared_objects'] ?? [] as $key => $version) {
                $this->objects->delete($source->storage_disk, $key, $version);
            }
            $this->objects->delete($source->storage_disk, $source->storage_key, $source->storage_version_id);
            $this->checkpoint($actor, $fileId, ['original_deleted_at' => now()]);
        }
        $source = $source->fresh();
        if ($source->markdown_deleted_at === null) {
            if ($source->ffs_handle !== null) {
                $assignment = $actor->assigned($fileId, 'outbox');
                if ($assignment->outbox_mutation_id === null) {
                    $assignment->update(['outbox_mutation_id' => 'wmut_'.Str::ulid()]);
                }
                $receipt = $this->filesystem->receipt($actor->workspaceId, $assignment->outbox_mutation_id);
                if ($receipt === null) {
                    $metadata = $this->filesystem->stat($actor->workspaceId, $source->ffs_handle);
                    $receipt = $this->storageMutation($actor, $source, ['mutation_id' => $assignment->outbox_mutation_id, 'operation' => 'delete', 'kind' => 'raw', 'handle' => $source->ffs_handle, 'expected_revision' => $metadata['revision']]);
                }
                if (($receipt['deleted'] ?? null) !== true || $receipt['handle'] !== $source->ffs_handle) {
                    throw new WikiException('storage_delete_unconfirmed', 503);
                }
            }
            $this->checkpoint($actor, $fileId, ['markdown_deleted_at' => now()]);
        }

        return $actor->transaction(function () use ($actor, $fileId): array {
            $this->state->lock($actor->workspaceId);
            $operation = $actor->operation();
            $assignment = $actor->assigned($fileId, 'outbox');
            $source = WikiSource::query()->where('project_id', $actor->projectId)->lockForUpdate()->findOrFail($fileId);
            if ($source->original_deleted_at === null || $source->markdown_deleted_at === null) {
                throw new WikiException('source_delete_unconfirmed', 503);
            }
            if ($source->lifecycle !== 'deleted') {
                $source->update(['lifecycle' => 'deleted', 'deleted_at' => now(), 'source_revision' => $source->source_revision + 1]);
                $this->events->file($operation, $source, 'deleted');
            }
            $this->summaries->clearForSource($actor->workspaceId, $fileId);
            $assignment->update(['status' => 'succeeded']);

            return $this->result($source, 'succeeded');
        });
    }

    private function fenceConversion(WikiActor $actor, WikiSource $source): WikiSource
    {
        $job = FileConversionJob::query()->where('file_id', $source->id)->first();
        if ($source->ffs_handle !== null || $job === null || ($source->metadata['conversion_creation_fenced'] ?? false)) {
            return $source;
        }
        $actor->operation();
        app(WorkspaceContentGuard::class)->run($actor->workspaceId, fn (): array => $this->filesystem->registerScope($actor->workspaceId));
        $receipt = $this->filesystem->receipt($actor->workspaceId, $job->mutation_id);
        if ($receipt === null) {
            $path = 'inbox/'.$source->id.'.md';
            $fence = $this->filesystem->leaseFence($actor->workspaceId, 'path:'.$path);
            $intent = $actor->transaction(function () use ($actor, $source, $path, $fence): WikiMutationIntent {
                $this->state->lock($actor->workspaceId);
                $actor->operation();
                $waiting = WikiMutationIntent::query()->where('workspace_id', $actor->workspaceId)->where('file_id', $source->id)->where('kind', 'conversion_barrier')->where('status', 'queued')->orderBy('created_at')->first();
                if ($waiting !== null) {
                    return $waiting;
                }

                return WikiMutationIntent::query()->create(['workspace_id' => $actor->workspaceId, 'created_by_user_id' => $actor->actorUserId, 'operation_id' => $actor->originId(), 'file_id' => $source->id, 'kind' => 'conversion_barrier', 'payload_hash' => hash('sha256', $path), 'priority' => 'lifecycle', 'metadata' => ['lease_request_id' => 'wl_'.Str::ulid(), 'expected_fence' => $fence, 'path' => $path, 'holder' => $actor->holder(), 'operation_id' => $actor->originId()]]);
            });
            try {
                app(WorkspaceContentGuard::class)->run($actor->workspaceId, fn (): mixed => $this->filesystem->fenceMissingCreation($actor->workspaceId, $path, $intent->metadata['lease_request_id'], $intent->metadata['expected_fence'], $intent->metadata['holder'], $intent->metadata['operation_id']));
                $actor->transaction(function () use ($actor, $intent): void {
                    $this->state->lock($actor->workspaceId);
                    $actor->operation();
                    $intent->update(['status' => 'applied']);
                });
            } catch (WikiException $error) {
                $receipt = $this->filesystem->receipt($actor->workspaceId, $job->mutation_id);
                if ($receipt === null) {
                    if ($error->errorCode === 'lease_lost') {
                        $actor->transaction(function () use ($actor, $intent): void {
                            $this->state->lock($actor->workspaceId);
                            $actor->operation();
                            $intent->update(['status' => 'rejected', 'error_code' => 'lease_lost']);
                        });
                    }
                    throw $error;
                }
            }
            $receipt ??= $this->filesystem->receipt($actor->workspaceId, $job->mutation_id);
        }

        return $actor->transaction(function () use ($actor, $source, $receipt): WikiSource {
            $this->state->lock($actor->workspaceId);
            $actor->operation();
            $current = WikiSource::query()->where('project_id', $actor->projectId)->lockForUpdate()->findOrFail($source->id);
            $values = ['metadata' => [...$current->metadata, 'conversion_creation_fenced' => true]];
            if ($receipt !== null) {
                if (($receipt['kind'] ?? null) !== 'raw' || ($receipt['status'] ?? null) !== 'applied') {
                    throw new WikiException('storage_receipt_mismatch', 503);
                }
                $values += ['ffs_handle' => $receipt['handle'], 'ffs_revision' => $receipt['revision'], 'ffs_checksum' => $receipt['checksum']];
            }
            $current->update($values);

            return $current;
        });
    }

    private function storageMutation(WikiActor $actor, WikiSource $source, array $payload): array
    {
        $existing = WikiMutationIntent::query()->find($payload['mutation_id']);
        if ($existing === null) {
            $expectedFence = $this->filesystem->leaseFence($actor->workspaceId, 'handle:'.$payload['handle']);
            $existing = $actor->transaction(function () use ($actor, $source, $payload, $expectedFence): WikiMutationIntent {
                $this->state->lock($actor->workspaceId);
                $actor->operation();

                return WikiMutationIntent::query()->firstOrCreate(['id' => $payload['mutation_id']], ['workspace_id' => $actor->workspaceId, 'created_by_user_id' => $actor->actorUserId, 'operation_id' => $actor->originId(), 'file_id' => $source->id, 'kind' => 'source_'.$payload['operation'], 'payload_hash' => hash('sha256', json_encode($payload, JSON_THROW_ON_ERROR)), 'expected_revision' => $payload['expected_revision'], 'priority' => 'lifecycle', 'metadata' => ['payload' => $payload, 'lease_request_id' => 'wl_'.Str::ulid(), 'expected_fence' => $expectedFence, 'holder' => $actor->holder()]]);
            });
        }
        $actor->operation();
        $metadata = $existing->metadata;
        try {
            $receipt = app(WorkspaceContentGuard::class)->run($actor->workspaceId, fn (): array => $this->filesystem->mutate($actor->workspaceId, $metadata['payload'], $metadata['holder'], $actor->originId(), 'lifecycle', $metadata['lease_request_id'], $metadata['expected_fence']));
        } catch (WikiException $error) {
            if ($error->errorCode !== 'lease_lost') {
                throw $error;
            }
            $receipt = $this->filesystem->receipt($actor->workspaceId, $existing->id);
            if ($receipt === null) {
                $currentDocument = $this->filesystem->stat($actor->workspaceId, $metadata['payload']['handle']);
                if ($currentDocument['revision'] !== $metadata['payload']['expected_revision']) {
                    throw new WikiException('revision_conflict');
                }
                $fence = $this->filesystem->leaseFence($actor->workspaceId, 'handle:'.$metadata['payload']['handle']);
                $metadata = $actor->transaction(function () use ($actor, $source, $existing, $fence): array {
                    $this->state->lock($actor->workspaceId);
                    $actor->operation();
                    $current = WikiSource::query()->where('project_id', $actor->projectId)->lockForUpdate()->findOrFail($source->id);
                    if ($existing->kind === 'source_move' && $current->withdrawn_at !== null) {
                        throw new WikiException('source_withdrawn');
                    }
                    $intent = WikiMutationIntent::query()->lockForUpdate()->findOrFail($existing->id);
                    if ($intent->attempt_count >= (int) config('wiki.technical_attempts', 3) - 1) {
                        throw new WikiException('technical_attempts_exhausted');
                    }
                    $metadata = [...$intent->metadata, 'holder' => $actor->holder(), 'lease_request_id' => 'wl_'.Str::ulid(), 'expected_fence' => $fence];
                    $intent->update(['metadata' => $metadata, 'attempt_count' => $intent->attempt_count + 1]);

                    return $metadata;
                });
                $receipt = app(WorkspaceContentGuard::class)->run($actor->workspaceId, fn (): array => $this->filesystem->mutate($actor->workspaceId, $metadata['payload'], $metadata['holder'], $actor->originId(), 'lifecycle', $metadata['lease_request_id'], $metadata['expected_fence']));
            }
        }
        $actor->transaction(function () use ($actor, $existing, $receipt): void {
            $this->state->lock($actor->workspaceId);
            $actor->operation();
            $existing->update(['status' => 'applied', 'receipt' => $receipt]);
        });

        return $receipt;
    }

    private function checkpoint(WikiActor $actor, string $fileId, array $values): void
    {
        $actor->transaction(function () use ($actor, $fileId, $values): void {
            $this->state->lock($actor->workspaceId);
            $actor->assigned($fileId, 'outbox');
            WikiSource::query()->whereKey($fileId)->where('project_id', $actor->projectId)->where('lifecycle', 'deleting')->update($values);
        });
    }

    private function hasReference(WikiSource $source): bool
    {
        return WikiCategoryEntry::query()->where('workspace_id', $source->workspace_id)->where('type', 'raw')->where('target_id', $source->id)->exists();
    }

    private function result(WikiSource $source, string $status): array
    {
        return ['file_id' => $source->id, 'status' => $status, 'source_revision' => $source->source_revision];
    }
}
