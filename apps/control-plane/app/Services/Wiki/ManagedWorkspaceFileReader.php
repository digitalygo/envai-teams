<?php

declare(strict_types=1);

namespace App\Services\Wiki;

use App\Http\Resources\v1\WorkspaceFile\WorkspaceFileResource;
use App\Models\FileConversionJob;
use App\Models\WikiArtifact;
use App\Models\WikiSource;
use App\Models\WikiWorkspaceState;
use App\Models\Workspace;
use App\Services\FakeFilesystem\Data\WorkspaceFileData;
use App\Services\Tenancy\ProjectContext;
use App\Services\Wiki\Data\ManagedWikiDocument;
use Carbon\CarbonImmutable;
use Illuminate\Http\Request;
use Illuminate\Support\Collection;

class ManagedWorkspaceFileReader
{
    private const INVENTORY_LIMIT = 1000;

    public function __construct(
        private readonly ManagedFilesystem $filesystem,
        private readonly ProjectContext $context,
    ) {}

    public function index(string $workspaceId, string $path): array
    {
        $workspace = $this->scope($workspaceId);
        $startedAt = hrtime(true);
        $revision = $this->catalogRevision($workspaceId);

        $result = match (true) {
            $path === '/wiki' => $this->root(),
            $path === '/wiki/raw' => $this->rawDirectory($workspace, $startedAt, $revision),
            $path === '/wiki/artifacts' => $this->artifactDirectory($workspace, $startedAt, $revision),
            $path === '/wiki/outbox' => $this->outboxDirectory($workspace, $startedAt, $revision),
            default => $this->fileIndex($workspace, $path),
        };

        $this->assertCatalogRevision($workspaceId, $revision);
        $this->assertResponseBudget($startedAt, $result);
        $this->assertScope($workspace);

        return $result;
    }

    public function download(string $workspaceId, string $path): array
    {
        $workspace = $this->scope($workspaceId);
        $document = $this->readableDocument($workspace, $path);
        $this->assertReadableDocument($workspace, $document);
        $stored = $this->filesystem->stat($workspaceId, $document->handle);
        $this->assertReadableDocument($workspace, $document);
        $this->assertStorageDocument($document, $stored);
        $document = $document->withSize($this->documentSize($stored));
        if ($document->size > (int) config('wiki.public_download.max_document_bytes', 1_000_000_000)) {
            throw new WikiException('wiki_listing_budget_exceeded', 503);
        }
        $this->assertReadableDocument($workspace, $document);
        $chunks = $this->filesystem->readChunks(
            $workspaceId,
            $document->handle,
            fn () => $this->assertReadableDocument($workspace, $document),
        );

        return [
            'descriptor' => $this->entry($document),
            'content' => null,
            'contentType' => 'text/markdown; charset=utf-8',
            'chunks' => $chunks,
            'size' => $document->size,
            'managed' => true,
        ];
    }

    private function scope(string $workspaceId): Workspace
    {
        if (! config('wiki.enabled', false)) {
            throw new WikiException('wiki_disabled', 403);
        }

        $workspace = Workspace::query()
            ->whereKey($workspaceId)
            ->whereNull('workspaces.deleted_at')
            ->whereHas('project', fn ($query) => $query->whereNull('deleted_at')->whereHas('company', fn ($company) => $company->whereNull('deleted_at')))
            ->first();

        if ($workspace === null || ! $this->context->isResolved() || $this->context->projectIdOrNull() !== $workspace->project_id) {
            throw new WikiException('forbidden_scope', 403);
        }

        return $workspace;
    }

    private function assertScope(Workspace $workspace): void
    {
        $current = $this->scope($workspace->getKey());

        if ($current->project_id !== $workspace->project_id) {
            throw new WikiException('forbidden_scope', 403);
        }
    }

    private function root(): array
    {
        $entries = array_map(
            fn (string $name): WorkspaceFileData => $this->directory('wiki/'.$name, $name),
            ['artifacts', 'outbox', 'raw'],
        );

        return [
            'descriptor' => $this->directory('wiki', 'wiki'),
            'entries' => $entries,
            'content' => null,
        ];
    }

    private function rawDirectory(Workspace $workspace, int $startedAt, int $revision): array
    {
        $sources = $this->sources($workspace, ['uploaded', 'inbox', 'raw'], true, $startedAt, $revision);
        $jobs = $this->conversionJobs($sources);
        $wikiSources = $sources
            ->map(fn (WikiSource $source): array => $this->sourceMetadata($source, $jobs->get($source->id), $source->lifecycle === 'raw'))
            ->values()
            ->all();
        $readableSources = $sources->filter(fn (WikiSource $source): bool => $source->lifecycle === 'raw' && $source->withdrawn_at === null);
        $documents = $this->inventoryDocuments($workspace, 'raw', $startedAt, $revision, $readableSources->isEmpty());
        $entries = $readableSources
            ->map(fn (WikiSource $source): WorkspaceFileData => $this->entry($this->sourceDocument($source, $documents)))
            ->sortBy(fn (WorkspaceFileData $entry): string => $entry->name)
            ->values()
            ->all();

        return [
            'descriptor' => $this->directory('wiki/raw', 'raw', ['wiki_sources' => $wikiSources]),
            'entries' => $entries,
            'content' => null,
        ];
    }

    private function artifactDirectory(Workspace $workspace, int $startedAt, int $revision): array
    {
        $artifacts = $this->artifacts($workspace, $startedAt, $revision);
        $documents = $this->inventoryDocuments($workspace, 'artifact', $startedAt, $revision, $artifacts->isEmpty());
        $entries = $artifacts
            ->map(fn (WikiArtifact $artifact): WorkspaceFileData => $this->entry($this->artifactDocument($artifact, $documents)))
            ->sortBy(fn (WorkspaceFileData $entry): string => $entry->name)
            ->values()
            ->all();

        return [
            'descriptor' => $this->directory('wiki/artifacts', 'artifacts'),
            'entries' => $entries,
            'content' => null,
        ];
    }

    private function outboxDirectory(Workspace $workspace, int $startedAt, int $revision): array
    {
        $sources = $this->sources($workspace, ['outbox', 'deleting'], false, $startedAt, $revision);
        $jobs = $this->conversionJobs($sources);
        $wikiSources = $sources
            ->map(fn (WikiSource $source): array => $this->sourceMetadata($source, $jobs->get($source->id), false))
            ->values()
            ->all();

        return [
            'descriptor' => $this->directory('wiki/outbox', 'outbox', ['wiki_sources' => $wikiSources]),
            'entries' => [],
            'content' => null,
        ];
    }

    private function fileIndex(Workspace $workspace, string $path): array
    {
        $document = $this->readableDocument($workspace, $path);
        $this->assertReadableDocument($workspace, $document);
        $stored = $this->filesystem->stat($workspace->getKey(), $document->handle);
        $this->assertReadableDocument($workspace, $document);
        $this->assertStorageDocument($document, $stored);
        $document = $document->withSize($this->documentSize($stored));
        $this->assertDocumentBudget($document->size);
        $this->assertReadableDocument($workspace, $document);
        $read = $this->filesystem->read(
            $workspace->getKey(),
            $document->handle,
            fn () => $this->assertReadableDocument($workspace, $document),
        );
        $this->assertStorageDocument($document, $read);
        if ($this->documentSize($read) !== $document->size || ! is_string($read['content'] ?? null)) {
            throw new WikiException('revision_conflict', 409);
        }
        $this->assertReadableDocument($workspace, $document);

        return [
            'descriptor' => $this->entry($document),
            'entries' => null,
            'content' => $read['content'],
        ];
    }

    private function readableDocument(Workspace $workspace, string $path): ManagedWikiDocument
    {
        if (! str_starts_with($path, '/wiki/raw/') && ! str_starts_with($path, '/wiki/artifacts/')) {
            throw new WikiException('source_unavailable', 404);
        }

        $relative = substr($path, strlen('/wiki/'));
        $this->assertRelativePath($relative);

        if (str_starts_with($relative, 'raw/')) {
            $source = WikiSource::query()
                ->where('workspace_id', $workspace->getKey())
                ->where('project_id', $workspace->project_id)
                ->where('canonical_raw_path', $relative)
                ->where('lifecycle', 'raw')
                ->whereNull('withdrawn_at')
                ->first();

            if ($source === null || ! is_string($source->ffs_handle) || ! is_int($source->ffs_revision) || ! is_string($source->ffs_checksum) || ! is_string($source->canonical_raw_path)) {
                throw new WikiException('source_unavailable', 404);
            }

            return new ManagedWikiDocument(
                'source',
                $source->id,
                $source->canonical_raw_path,
                $source->ffs_handle,
                $source->ffs_revision,
                $source->ffs_checksum,
                'raw',
                $this->timestamp($source->created_at),
                $this->timestamp($source->updated_at),
                0,
                $source,
            );
        }

        $artifact = WikiArtifact::query()
            ->where('workspace_id', $workspace->getKey())
            ->where('path', $relative)
            ->where('status', 'live')
            ->first();

        if ($artifact === null || ! is_string($artifact->ffs_handle) || ! is_int($artifact->revision) || ! is_string($artifact->checksum) || ! is_string($artifact->path)) {
            throw new WikiException('artifact_unavailable', 404);
        }

        return new ManagedWikiDocument(
            'artifact',
            $artifact->id,
            $artifact->path,
            $artifact->ffs_handle,
            $artifact->revision,
            $artifact->checksum,
            'live',
            $this->timestamp($artifact->created_at),
            $this->timestamp($artifact->updated_at),
            0,
            $artifact,
        );
    }

    private function assertReadableDocument(Workspace $workspace, ManagedWikiDocument $document): void
    {
        $this->assertScope($workspace);

        if ($document->kind === 'source') {
            $readable = WikiSource::query()
                ->whereKey($document->id)
                ->where('workspace_id', $workspace->getKey())
                ->where('project_id', $workspace->project_id)
                ->where('lifecycle', 'raw')
                ->whereNull('withdrawn_at')
                ->where('ffs_handle', $document->handle)
                ->where('ffs_revision', $document->revision)
                ->where('ffs_checksum', $document->checksum)
                ->exists();

            if (! $readable) {
                throw new WikiException('source_unavailable', 404);
            }

            return;
        }

        $readable = WikiArtifact::query()
            ->whereKey($document->id)
            ->where('workspace_id', $workspace->getKey())
            ->where('status', 'live')
            ->where('ffs_handle', $document->handle)
            ->where('revision', $document->revision)
            ->where('checksum', $document->checksum)
            ->exists();

        if (! $readable) {
            throw new WikiException('artifact_unavailable', 404);
        }
    }

    private function assertStorageDocument(ManagedWikiDocument $document, array $stored): void
    {
        $kind = $document->kind === 'source' ? 'raw' : 'artifact';

        if (($stored['handle'] ?? null) !== $document->handle || ($stored['path'] ?? null) !== $document->path || ($stored['kind'] ?? null) !== $kind || ($stored['deleted'] ?? false)) {
            throw new WikiException('storage_identity_mismatch', 503);
        }

        if (($stored['revision'] ?? null) !== $document->revision) {
            throw new WikiException('revision_conflict', 409);
        }

        if (! hash_equals($document->checksum, (string) ($stored['checksum'] ?? ''))) {
            throw new WikiException('storage_checksum_mismatch', 503);
        }
    }

    private function documentSize(array $stored): int
    {
        $size = $stored['total_bytes'] ?? null;

        if (! is_int($size) || $size < 0) {
            throw new WikiException('malformed_storage_response', 503);
        }

        return $size;
    }

    private function sourceDocument(WikiSource $source, array $documents): ManagedWikiDocument
    {
        if (! is_string($source->ffs_handle) || ! is_int($source->ffs_revision) || ! is_string($source->ffs_checksum) || ! is_string($source->canonical_raw_path)) {
            throw new WikiException('storage_identity_mismatch', 503);
        }

        $stored = $documents[$source->ffs_handle] ?? null;

        if (! is_array($stored)) {
            throw new WikiException('storage_identity_mismatch', 503);
        }

        $document = new ManagedWikiDocument(
            'source',
            $source->id,
            $source->canonical_raw_path,
            $source->ffs_handle,
            $source->ffs_revision,
            $source->ffs_checksum,
            'raw',
            $this->timestamp($source->created_at),
            $this->timestamp($source->updated_at),
            0,
            $source,
        );
        $this->assertStorageDocument($document, $stored);

        return $document->withSize($this->documentSize($stored));
    }

    private function artifactDocument(WikiArtifact $artifact, array $documents): ManagedWikiDocument
    {
        if (! is_string($artifact->ffs_handle) || ! is_int($artifact->revision) || ! is_string($artifact->checksum) || ! is_string($artifact->path)) {
            throw new WikiException('storage_identity_mismatch', 503);
        }

        $stored = $documents[$artifact->ffs_handle] ?? null;

        if (! is_array($stored)) {
            throw new WikiException('storage_identity_mismatch', 503);
        }

        $document = new ManagedWikiDocument(
            'artifact',
            $artifact->id,
            $artifact->path,
            $artifact->ffs_handle,
            $artifact->revision,
            $artifact->checksum,
            'live',
            $this->timestamp($artifact->created_at),
            $this->timestamp($artifact->updated_at),
            0,
            $artifact,
        );
        $this->assertStorageDocument($document, $stored);

        return $document->withSize($this->documentSize($stored));
    }

    private function entry(ManagedWikiDocument $document): WorkspaceFileData
    {
        return new WorkspaceFileData(
            $document->path,
            $document->name,
            'file',
            $document->size,
            $document->updatedAt,
            'text/markdown',
            ['wiki' => $document->wiki()],
        );
    }

    private function directory(string $path, string $name, array $extra = []): WorkspaceFileData
    {
        return new WorkspaceFileData($path, $name, 'directory', 0, null, null, $extra);
    }

    private function sources(Workspace $workspace, array $lifecycles, bool $active, int $startedAt, int $revision): Collection
    {
        $pageSize = max(1, (int) config('wiki.public_listing.page_size', 500));
        $base = WikiSource::query()
            ->where('workspace_id', $workspace->getKey())
            ->where('project_id', $workspace->project_id)
            ->whereIn('lifecycle', $lifecycles);

        if ($active) {
            $base->whereNull('withdrawn_at');
        }

        $expected = $base->count();
        $items = collect();
        $lastId = '';
        $seen = [];
        $pages = 0;

        while (true) {
            $this->assertTimeBudget($startedAt);
            $this->assertCatalogRevision($workspace->getKey(), $revision);
            $this->assertPageBudget(++$pages);
            $rows = (clone $base)
                ->where('id', '>', $lastId)
                ->orderBy('id')
                ->limit($pageSize)
                ->get();

            if ($rows->isEmpty()) {
                break;
            }

            foreach ($rows as $row) {
                $items->push($row);
            }

            $lastId = (string) $rows->last()->getKey();

            if (isset($seen[$lastId])) {
                throw new WikiException('inventory_cursor_conflict', 409);
            }

            $seen[$lastId] = true;
            $this->assertEntryBudget($items->count());

            if ($rows->count() < $pageSize) {
                break;
            }
        }

        if ($items->count() !== $expected || $base->count() !== $expected) {
            throw new WikiException('revision_conflict', 409);
        }

        return $items;
    }

    private function artifacts(Workspace $workspace, int $startedAt, int $revision): Collection
    {
        $pageSize = max(1, (int) config('wiki.public_listing.page_size', 500));
        $base = WikiArtifact::query()
            ->where('workspace_id', $workspace->getKey())
            ->where('status', 'live');

        $expected = $base->count();
        $items = collect();
        $lastId = '';
        $seen = [];
        $pages = 0;

        while (true) {
            $this->assertTimeBudget($startedAt);
            $this->assertCatalogRevision($workspace->getKey(), $revision);
            $this->assertPageBudget(++$pages);
            $rows = (clone $base)
                ->where('id', '>', $lastId)
                ->orderBy('id')
                ->limit($pageSize)
                ->get();

            if ($rows->isEmpty()) {
                break;
            }

            foreach ($rows as $row) {
                $items->push($row);
            }

            $lastId = (string) $rows->last()->getKey();

            if (isset($seen[$lastId])) {
                throw new WikiException('inventory_cursor_conflict', 409);
            }

            $seen[$lastId] = true;
            $this->assertEntryBudget($items->count());

            if ($rows->count() < $pageSize) {
                break;
            }
        }

        if ($items->count() !== $expected || $base->count() !== $expected) {
            throw new WikiException('revision_conflict', 409);
        }

        return $items;
    }

    private function inventoryDocuments(Workspace $workspace, string $kind, int $startedAt, int $revision, bool $allowUnregisteredScope): array
    {
        $cursor = '';
        $seen = [];
        $documents = [];
        $inventoryRevision = null;
        $totalCount = null;
        $pages = 0;

        while (true) {
            $this->assertTimeBudget($startedAt);
            $this->assertCatalogRevision($workspace->getKey(), $revision);
            $this->assertPageBudget(++$pages);
            $this->assertScope($workspace);
            try {
                $page = $this->filesystem->inventory($workspace->getKey(), [
                    'kind' => $kind,
                    'limit' => self::INVENTORY_LIMIT,
                    'cursor' => $cursor,
                ]);
            } catch (WikiException $exception) {
                if ($allowUnregisteredScope && $cursor === '' && $exception->status === 404 && $exception->errorCode === 'not_found') {
                    return [];
                }

                throw $exception;
            }
            $this->assertScope($workspace);
            $this->assertInventoryPage($page);

            if ($inventoryRevision === null) {
                $inventoryRevision = $page['inventory_revision'];
                $totalCount = $page['total_count'];
            } elseif ($page['inventory_revision'] !== $inventoryRevision || $page['total_count'] !== $totalCount) {
                throw new WikiException('revision_conflict', 409);
            }

            foreach ($page['entries'] as $stored) {
                $this->assertInventoryDocument($stored, $kind);
                $handle = $stored['handle'];

                if (isset($documents[$handle])) {
                    throw new WikiException('inventory_cursor_conflict', 409);
                }

                $documents[$handle] = $stored;
                $this->assertEntryBudget(count($documents));
            }

            if ($page['is_complete']) {
                if ($page['next_cursor'] !== null || count($documents) !== $totalCount) {
                    throw new WikiException('incomplete_inventory', 503);
                }

                break;
            }

            $next = $page['next_cursor'];

            if (! is_string($next) || $next === '' || isset($seen[$next])) {
                throw new WikiException('inventory_cursor_conflict', 409);
            }

            $seen[$next] = true;
            $cursor = $next;
        }

        return $kind === 'raw'
            ? array_filter($documents, fn (array $stored): bool => str_starts_with($stored['path'], 'raw/'))
            : $documents;
    }

    private function assertInventoryPage(array $page): void
    {
        if (
            ! array_key_exists('entries', $page)
            || ! is_array($page['entries'])
            || ! array_is_list($page['entries'])
            || ! is_int($page['inventory_revision'] ?? null)
            || ! is_int($page['total_count'] ?? null)
            || ($page['total_count'] ?? -1) < 0
            || ! is_bool($page['is_complete'] ?? null)
            || (($page['next_cursor'] ?? null) !== null && ! is_string($page['next_cursor']))
            || ($page['is_complete'] && ($page['next_cursor'] ?? null) !== null)
        ) {
            throw new WikiException('malformed_storage_response', 503);
        }
    }

    private function assertInventoryDocument(mixed $stored, string $kind): void
    {
        if (! is_array($stored)) {
            throw new WikiException('malformed_storage_response', 503);
        }

        $path = $stored['path'] ?? null;
        $prefixes = $kind === 'artifact' ? ['artifacts/'] : ['inbox/', 'raw/', 'outbox/'];

        if (
            ! is_string($stored['handle'] ?? null)
            || $stored['handle'] === ''
            || ! is_string($path)
            || ! array_any($prefixes, fn (string $prefix): bool => str_starts_with($path, $prefix))
            || ! str_ends_with($path, '.md')
            || str_contains($path, '..')
            || str_contains($path, '\\')
            || str_contains($path, '//')
            || preg_match('/[\x00-\x20\x7f]/', $path) === 1
            || ($stored['kind'] ?? null) !== $kind
            || ! is_int($stored['revision'] ?? null)
            || ($stored['revision'] ?? 0) < 1
            || ! is_string($stored['checksum'] ?? null)
            || preg_match('/^[a-f0-9]{64}$/D', $stored['checksum']) !== 1
            || ! is_int($stored['total_bytes'] ?? null)
            || ($stored['total_bytes'] ?? -1) < 0
            || ($stored['deleted'] ?? false)
        ) {
            throw new WikiException('malformed_storage_response', 503);
        }
    }

    private function assertRelativePath(string $path): void
    {
        if (
            $path === ''
            || str_starts_with($path, '/')
            || str_ends_with($path, '/')
            || str_contains($path, '..')
            || str_contains($path, '\\')
            || str_contains($path, '//')
            || ! str_ends_with($path, '.md')
            || preg_match('/[\x00-\x20\x7f]/', $path) === 1
        ) {
            throw new WikiException('source_unavailable', 404);
        }

        foreach (explode('/', $path) as $segment) {
            if ($segment === '' || $segment === '.' || $segment === '..') {
                throw new WikiException('source_unavailable', 404);
            }
        }
    }

    private function conversionJobs(Collection $sources): Collection
    {
        $ids = $sources->map(fn (WikiSource $source): string => (string) $source->getKey())->all();

        if ($ids === []) {
            return collect();
        }

        return FileConversionJob::query()->whereIn('file_id', $ids)->get()->keyBy('file_id');
    }

    private function sourceMetadata(WikiSource $source, ?FileConversionJob $job, bool $readable): array
    {
        $recoverable = $job !== null
            && $job->next_retry_at !== null
            && in_array($job->status, ['running', 'outcome_unknown', 'failed'], true)
            && ! ($job->metadata['technical_retry_exhausted'] ?? false)
            && $source->conversion_status !== 'completed'
            && $source->withdrawn_at === null
            && ! in_array($source->lifecycle, ['outbox', 'deleting', 'deleted'], true);
        $errorCode = $source->conversion_status === 'completed' ? null : $job?->error_code;

        if ($errorCode !== null && ! is_string($errorCode)) {
            $errorCode = 'conversion_failed';
        }

        if (is_string($errorCode) && preg_match('/^[a-z][a-z0-9_]{0,119}$/D', $errorCode) !== 1) {
            $errorCode = 'conversion_failed';
        }

        $path = $readable && is_string($source->canonical_raw_path) ? $source->canonical_raw_path : null;

        return [
            'id' => $source->id,
            'file_id' => $source->id,
            'kind' => 'source',
            'name' => $source->original_name,
            'original_name' => $source->original_name,
            'path' => $path,
            'canonical_raw_path' => $path,
            'mime_type' => $source->mime_type,
            'byte_size' => (int) $source->byte_size,
            'lifecycle' => $source->lifecycle,
            'status' => $source->lifecycle,
            'source_revision' => (int) $source->source_revision,
            'revision' => (int) $source->source_revision,
            'conversion' => [
                'status' => $source->conversion_status,
                'error_code' => $errorCode,
                'recoverable' => $recoverable,
                'next_retry_at' => $recoverable ? $job?->next_retry_at?->toIso8601String() : null,
            ],
            'indexing' => ['status' => $source->indexing_status],
            'error_code' => $errorCode,
            'recoverable' => $recoverable,
            'created_at' => $this->timestampString($source->created_at),
            'updated_at' => $this->timestampString($source->updated_at),
        ];
    }

    private function catalogRevision(string $workspaceId): int
    {
        return (int) (WikiWorkspaceState::query()->whereKey($workspaceId)->value('catalog_revision') ?? 0);
    }

    private function assertCatalogRevision(string $workspaceId, int $expected): void
    {
        if ($this->catalogRevision($workspaceId) !== $expected) {
            throw new WikiException('revision_conflict', 409);
        }
    }

    private function assertTimeBudget(int $startedAt): void
    {
        $elapsed = (hrtime(true) - $startedAt) / 1_000_000_000;

        if ($elapsed > (float) config('wiki.public_listing.max_seconds', 10.0)) {
            throw new WikiException('wiki_listing_budget_exceeded', 503);
        }
    }

    private function assertPageBudget(int $pages): void
    {
        if ($pages > (int) config('wiki.public_listing.max_pages', 50)) {
            throw new WikiException('wiki_listing_budget_exceeded', 503);
        }
    }

    private function assertEntryBudget(int $entries): void
    {
        if ($entries > (int) config('wiki.public_listing.max_entries', 10000)) {
            throw new WikiException('wiki_listing_budget_exceeded', 503);
        }
    }

    private function assertDocumentBudget(int $size): void
    {
        if ($size > (int) config('wiki.public_listing.max_document_bytes', 64 * 1024 * 1024)) {
            throw new WikiException('wiki_listing_budget_exceeded', 503);
        }
    }

    private function assertResponseBudget(int $startedAt, array $result): void
    {
        $this->assertTimeBudget($startedAt);
        $resource = new WorkspaceFileResource($result['descriptor'], $result['entries'], $result['content']);
        $json = json_encode(
            ['data' => $resource->toArray(app(Request::class))],
            JSON_THROW_ON_ERROR | JSON_INVALID_UTF8_SUBSTITUTE,
        );

        if (strlen($json) > (int) config('wiki.public_listing.max_bytes', 8 * 1024 * 1024)) {
            throw new WikiException('wiki_listing_budget_exceeded', 503);
        }
    }

    private function timestamp(mixed $value): ?CarbonImmutable
    {
        return $value === null ? null : CarbonImmutable::parse((string) $value);
    }

    private function timestampString(mixed $value): ?string
    {
        return $this->timestamp($value)?->toIso8601String();
    }
}
