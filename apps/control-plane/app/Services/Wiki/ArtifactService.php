<?php

declare(strict_types=1);

namespace App\Services\Wiki;

use App\Models\WikiArtifact;
use App\Models\WikiCategory;
use App\Models\WikiCategoryEntry;
use App\Models\WikiMutationIntent;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

final class ArtifactService
{
    public function __construct(private WikiState $state, private ManagedFilesystem $filesystem, private CatalogService $catalog) {}

    public function resolve(WikiActor $actor, array $arguments): array
    {
        $actor->requireRole('retrieval', 'outbox', 'inbox');
        $query = WikiArtifact::query()->where('workspace_id', $actor->workspaceId)->where('status', 'live');
        foreach (['artifact_id' => 'id', 'ffs_handle' => 'ffs_handle', 'path' => 'path'] as $input => $column) {
            if (isset($arguments[$input])) {
                return $this->describe($query->where($column, $arguments[$input])->firstOrFail());
            }
        }
        throw new WikiException('artifact_identity_required', 422);
    }

    public function register(WikiActor $actor, array $arguments): array
    {
        $actor->requireRole('retrieval', 'outbox');
        $operation = $arguments['operation'] ?? '';
        if (! in_array($operation, ['create', 'update', 'delete'], true) || ! preg_match('/^[a-f0-9]{64}$/D', $arguments['payload_hash'] ?? '') || ! isset($arguments['expected_fence'])) {
            throw new WikiException('invalid_artifact_mutation', 422);
        }
        if ($operation === 'delete') {
            $actor->requireRole('outbox');
        }
        if ($operation === 'create') {
            $actor->requireRole('retrieval');
        }
        if ($operation !== 'delete' && ! preg_match('/^[a-f0-9]{64}$/D', $arguments['expected_checksum'] ?? '')) {
            throw new WikiException('artifact_checksum_required', 422);
        }
        $renewable = ($arguments['renew_lease'] ?? false) ? $this->verifyRenewal($actor, $arguments) : false;

        return $actor->transaction(function () use ($actor, $arguments, $operation, $renewable): array {
            $this->state->lock($actor->workspaceId);
            $actor->operation();
            $existing = WikiMutationIntent::query()->whereKey($arguments['mutation_id'])->first();
            if ($existing !== null) {
                if ($existing->workspace_id !== $actor->workspaceId || $existing->created_by_user_id !== $actor->actorUserId || $existing->payload_hash !== $arguments['payload_hash']) {
                    throw new WikiException('idempotency_conflict');
                }
                if ($renewable && $existing->status !== 'applied') {
                    if ($existing->attempt_count >= (int) config('wiki.technical_attempts', 3) - 1) {
                        throw new WikiException('technical_attempts_exhausted');
                    }
                    $existing->update(['attempt_count' => $existing->attempt_count + 1, 'metadata' => [...$existing->metadata, 'holder' => $actor->holder(), 'lease_request_id' => 'wl_'.Str::ulid(), 'expected_fence' => (int) $arguments['expected_fence']]]);
                }

                return $this->registration($existing);
            }
            $artifact = null;
            if ($operation !== 'create') {
                $artifact = WikiArtifact::query()->where('workspace_id', $actor->workspaceId)->whereKey($arguments['artifact_id'] ?? '')->where('status', 'live')->firstOrFail();
                if ($artifact->revision !== (int) ($arguments['expected_revision'] ?? -1)) {
                    throw new WikiException('revision_conflict');
                }
            }
            $path = $artifact?->path ?? ($arguments['path'] ?? '');
            if (! str_starts_with($path, 'artifacts/') || str_contains($path, '..') || str_contains($path, '\\') || str_contains($path, '//') || preg_match('/[\x00-\x20\x7f]/', $path) || str_ends_with($path, '/')) {
                throw new WikiException('invalid_artifact_path', 422);
            }
            $intent = WikiMutationIntent::query()->create(['id' => $arguments['mutation_id'], 'workspace_id' => $actor->workspaceId, 'created_by_user_id' => $actor->actorUserId, 'operation_id' => $actor->proof['operation_id'] ?? null, 'artifact_id' => $artifact?->id ?? 'wart_'.Str::ulid(), 'kind' => 'artifact_'.$operation, 'payload_hash' => $arguments['payload_hash'], 'expected_revision' => $artifact?->revision, 'priority' => $actor->role(), 'metadata' => ['operation' => $operation, 'path' => $path, 'ffs_handle' => $artifact?->ffs_handle, 'lease_request_id' => 'wl_'.Str::ulid(), 'expected_fence' => (int) $arguments['expected_fence'], 'holder' => $actor->holder(), 'expected_revision' => $artifact?->revision, 'expected_checksum' => $operation === 'delete' ? $artifact?->checksum : ($arguments['expected_checksum'] ?? null)]]);

            return $this->registration($intent);
        });
    }

    public function project(WikiActor $actor, string $mutationId): array
    {
        $actor->requireRole('retrieval', 'outbox');

        return $this->reconcile($mutationId, $actor);
    }

    public function reconcile(string $mutationId, ?WikiActor $actor = null): array
    {
        $intent = WikiMutationIntent::query()->whereKey($mutationId)->firstOrFail();
        if ($actor !== null && ($intent->workspace_id !== $actor->workspaceId || $intent->created_by_user_id !== $actor->actorUserId)) {
            throw new WikiException('forbidden_scope', 403);
        }
        if (! in_array($intent->kind, ['artifact_create', 'artifact_update', 'artifact_delete'], true)) {
            throw new WikiException('invalid_mutation_kind', 422);
        }
        $receipt = $this->filesystem->receipt($intent->workspace_id, $mutationId);
        if ($receipt === null) {
            throw new WikiException('storage_outcome_unknown', 503);
        }

        return DB::transaction(function () use ($actor, $intent, $receipt): array {
            $state = $this->state->lock($intent->workspace_id);
            $actor?->operation();
            $metadata = $intent->metadata;
            if (($receipt['status'] ?? null) !== 'applied' || ($receipt['kind'] ?? null) !== 'artifact' || ($receipt['path'] ?? null) !== $metadata['path'] || isset($metadata['ffs_handle']) && $metadata['ffs_handle'] !== $receipt['handle']) {
                throw new WikiException('storage_identity_mismatch', 503);
            }
            if (($receipt['mutation_id'] ?? null) !== $intent->id || ($metadata['expected_checksum'] ?? null) !== null && ! hash_equals($metadata['expected_checksum'], (string) ($receipt['checksum'] ?? ''))) {
                throw new WikiException('storage_receipt_mismatch', 503);
            }
            if (($metadata['operation'] === 'delete') !== ($receipt['deleted'] ?? false) || ($receipt['revision'] ?? null) !== (int) ($intent->expected_revision ?? 0) + 1) {
                throw new WikiException('storage_receipt_mismatch', 503);
            }
            $artifact = WikiArtifact::query()->whereKey($intent->artifact_id)->first();
            if ($artifact === null) {
                if ($metadata['operation'] !== 'create' || $receipt['deleted']) {
                    throw new WikiException('artifact_missing');
                }
                $artifact = WikiArtifact::query()->create(['id' => $intent->artifact_id, 'created_by_user_id' => $intent->created_by_user_id, 'workspace_id' => $intent->workspace_id, 'ffs_handle' => $receipt['handle'], 'path' => $receipt['path'], 'revision' => $receipt['revision'], 'checksum' => $receipt['checksum'], 'status' => 'live']);
            } elseif ($receipt['revision'] > $artifact->revision) {
                if ($artifact->ffs_handle !== $receipt['handle'] || $artifact->status === 'deleted') {
                    throw new WikiException('artifact_identity_conflict');
                }
                $artifact->update(['revision' => $receipt['revision'], 'checksum' => $receipt['checksum'], 'status' => $receipt['deleted'] ? 'deleted' : 'live']);
            }
            if ($artifact->status === 'deleted') {
                WikiCategoryEntry::query()->where('workspace_id', $intent->workspace_id)->where('type', 'artifact')->where('target_id', $artifact->id)->delete();
                $this->catalog->removeEmptyCategories($intent->workspace_id);
            }
            if ($intent->status !== 'applied') {
                $intent->update(['status' => 'applied', 'receipt' => $receipt]);
                $this->state->changed($state);
            }

            $actor?->operation();

            return $this->describe($artifact);
        });
    }

    public function requestReference(WikiActor $actor, array $arguments): array
    {
        $actor->requireRole('retrieval', 'outbox');
        if (trim($arguments['description'] ?? '') === '') {
            throw new WikiException('empty_catalog_description', 422);
        }
        $hash = hash('sha256', json_encode(array_intersect_key($arguments, array_flip(['artifact_id', 'category_id', 'expected_revision', 'description'])), JSON_THROW_ON_ERROR));
        $intent = $actor->transaction(function () use ($actor, $arguments, $hash): WikiMutationIntent {
            $this->state->lock($actor->workspaceId);
            $actor->operation();
            $existing = WikiMutationIntent::query()->whereKey($arguments['mutation_id'])->first();
            if ($existing !== null) {
                if ($existing->workspace_id !== $actor->workspaceId || $existing->payload_hash !== $hash) {
                    throw new WikiException('idempotency_conflict');
                }

                return $existing;
            }
            WikiCategory::query()->where('workspace_id', $actor->workspaceId)->whereKey($arguments['category_id'])->firstOrFail();
            WikiArtifact::query()->where('workspace_id', $actor->workspaceId)->whereKey($arguments['artifact_id'])->where('status', 'live')->firstOrFail();

            return WikiMutationIntent::query()->create(['id' => $arguments['mutation_id'], 'workspace_id' => $actor->workspaceId, 'created_by_user_id' => $actor->actorUserId, 'artifact_id' => $arguments['artifact_id'], 'category_id' => $arguments['category_id'], 'kind' => 'artifact_reference', 'payload_hash' => $hash, 'expected_revision' => $arguments['expected_revision'], 'priority' => $actor->role(), 'metadata' => ['description' => $arguments['description']]]);
        });
        if ($actor->role() === 'outbox') {
            $this->applyReference($intent->id, $actor);
        }

        return $this->mutationStatus($actor, $intent->id);
    }

    public function applyReference(string $mutationId, ?WikiActor $actor = null): void
    {
        $callback = function () use ($mutationId): void {
            $intent = WikiMutationIntent::query()->findOrFail($mutationId);
            $state = $this->state->lock($intent->workspace_id);
            $intent = WikiMutationIntent::query()->lockForUpdate()->findOrFail($mutationId);
            if ($intent->status !== 'queued' || $intent->kind !== 'artifact_reference') {
                return;
            }
            $category = WikiCategory::query()->where('workspace_id', $intent->workspace_id)->whereKey($intent->category_id)->first();
            $artifact = WikiArtifact::query()->where('workspace_id', $intent->workspace_id)->whereKey($intent->artifact_id)->where('status', 'live')->first();
            if ($category === null || $artifact === null || $artifact->revision !== $intent->expected_revision) {
                $intent->update(['status' => 'rejected', 'error_code' => $category === null ? 'category_deleted' : ($artifact === null ? 'artifact_deleted' : 'revision_conflict')]);

                return;
            }
            WikiCategoryEntry::query()->updateOrCreate(['workspace_id' => $intent->workspace_id, 'category_id' => $category->id, 'type' => 'artifact', 'canonical_path' => $artifact->path], ['target_id' => $artifact->id, 'description' => $intent->metadata['description'], 'inserted_at' => WikiCategoryEntry::query()->where('category_id', $category->id)->where('type', 'artifact')->where('target_id', $artifact->id)->value('inserted_at') ?? now()]);
            $intent->update(['status' => 'applied']);
            $this->state->changed($state);
        };
        if ($actor === null) {
            DB::transaction($callback);
        } else {
            $actor->transaction($callback);
        }
    }

    public function removeReference(WikiActor $actor, string $artifactId, string $categoryId): array
    {
        $actor->requireRole('outbox');

        return $actor->transaction(function () use ($actor, $artifactId, $categoryId): array {
            $state = $this->state->lock($actor->workspaceId);
            $actor->operation();
            WikiCategoryEntry::query()->where('workspace_id', $actor->workspaceId)->where('category_id', $categoryId)->where('type', 'artifact')->where('target_id', $artifactId)->delete();
            $this->catalog->removeEmptyCategories($actor->workspaceId);
            $this->state->changed($state);

            return ['status' => 'applied'];
        });
    }

    public function mutationStatus(WikiActor $actor, string $mutationId): array
    {
        $actor->operation();
        $intent = WikiMutationIntent::query()->where('workspace_id', $actor->workspaceId)->whereKey($mutationId)->firstOrFail();

        return ['mutation_id' => $intent->id, 'status' => $intent->status, 'error_code' => $intent->error_code];
    }

    private function verifyRenewal(WikiActor $actor, array $arguments): bool
    {
        $intent = WikiMutationIntent::query()->where('workspace_id', $actor->workspaceId)->whereKey($arguments['mutation_id'])->firstOrFail();
        if ($intent->payload_hash !== $arguments['payload_hash']) {
            throw new WikiException('idempotency_conflict');
        }
        if ($this->filesystem->receipt($actor->workspaceId, $intent->id) !== null) {
            return false;
        }
        $metadata = $intent->metadata;
        if ($metadata['operation'] === 'create' && $this->filesystem->statPath($actor->workspaceId, $metadata['path']) !== null) {
            throw new WikiException('revision_conflict');
        }
        if ($metadata['operation'] !== 'create') {
            $current = $this->filesystem->stat($actor->workspaceId, $metadata['ffs_handle']);
            if ($current['revision'] !== $intent->expected_revision || $current['handle'] !== $metadata['ffs_handle']) {
                throw new WikiException('revision_conflict');
            }
        }

        return true;
    }

    private function registration(WikiMutationIntent $intent): array
    {
        return ['mutation_id' => $intent->id, 'status' => $intent->status, 'artifact_id' => $intent->artifact_id] + $intent->metadata;
    }

    private function describe(WikiArtifact $artifact): array
    {
        return ['artifact_id' => $artifact->id, 'ffs_handle' => $artifact->ffs_handle, 'path' => $artifact->path, 'revision' => $artifact->revision, 'checksum' => $artifact->checksum, 'status' => $artifact->status];
    }
}
