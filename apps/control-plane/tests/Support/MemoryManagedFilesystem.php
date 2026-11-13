<?php

declare(strict_types=1);

namespace Tests\Support;

use App\Services\Wiki\ManagedFilesystem;
use App\Services\Wiki\WikiException;
use Closure;
use Generator;

class MemoryManagedFilesystem extends ManagedFilesystem
{
    public array $receipts = [];

    public array $documents = [];

    public array $inventoryPages = [];

    public array $inventoryRequests = [];

    public int $mutationCalls = 0;

    public ?Closure $duringMutation = null;

    public ?Closure $duringFullRead = null;

    public ?Closure $duringRead = null;

    public ?Closure $duringInventory = null;

    public bool $failMutation = false;

    public bool $barrierQueued = false;

    public array $barrierRequests = [];

    public function registerScope(string $workspaceId): array
    {
        return ['root_path' => '/workspaces/'.$workspaceId.'/wiki'];
    }

    public function fenceMissingCreation(string $workspaceId, string $path, string $leaseRequestId, int $expectedFence, string $holder, string $operationId): void
    {
        $this->barrierRequests[] = $leaseRequestId;
        if ($this->barrierQueued) {
            throw new WikiException('conversion_pending');
        }
    }

    public function receipt(string $workspaceId, string $mutationId): ?array
    {
        return $this->receipts[$mutationId] ?? null;
    }

    public function statPath(string $workspaceId, string $path): ?array
    {
        foreach ($this->documents as $document) {
            if (($document['path'] ?? null) === $path && ! ($document['deleted'] ?? false)) {
                unset($document['content']);

                return $document;
            }
        }

        return null;
    }

    public function leaseFence(string $workspaceId, string $resource): int
    {
        return 0;
    }

    public function stat(string $workspaceId, string $handle): array
    {
        $document = $this->documents[$handle] ?? ['handle' => $handle, 'revision' => 1, 'checksum' => hash('sha256', 'text')];
        unset($document['content']);

        return $document;
    }

    public function read(string $workspaceId, string $handle, ?Closure $assertReadable = null): array
    {
        $assertReadable?->__invoke();
        $document = $this->documents[$handle] ?? null;

        if ($document === null || ($document['deleted'] ?? false)) {
            throw new WikiException('not_found', 404);
        }

        $document['handle'] ??= $handle;
        $document['revision'] ??= 1;
        $document['checksum'] ??= hash('sha256', 'text');
        $content = $document['content'] ?? 'text';

        if (! is_string($content)) {
            throw new WikiException('malformed_storage_response', 503);
        }

        $document['content'] = $content;
        $document['total_bytes'] ??= strlen($content);
        $document['is_complete'] = true;
        $document['next_offset'] = null;

        if (! is_int($document['total_bytes']) || strlen($content) !== $document['total_bytes'] || ! hash_equals($document['checksum'], hash('sha256', $content))) {
            throw new WikiException('storage_checksum_mismatch', 503);
        }

        if ($this->duringFullRead !== null) {
            ($this->duringFullRead)();
        }

        $assertReadable?->__invoke();

        return $document;
    }

    public function readChunks(string $workspaceId, string $handle, ?Closure $assertReadable = null): Generator
    {
        $document = $this->read($workspaceId, $handle);

        foreach (str_split($document['content'], 65_536) as $chunk) {
            $assertReadable?->__invoke();
            yield $chunk;

            if ($this->duringRead !== null) {
                ($this->duringRead)();
            }
        }

        $assertReadable?->__invoke();
    }

    public function inventory(string $workspaceId, array $filters = []): array
    {
        $kind = (string) ($filters['kind'] ?? '');
        $cursor = (string) ($filters['cursor'] ?? '');
        $this->inventoryRequests[] = ['workspace_id' => $workspaceId, 'kind' => $kind, 'cursor' => $cursor];
        $page = $this->inventoryPages[$kind][$cursor] ?? [
            'entries' => [],
            'inventory_revision' => 1,
            'examined_count' => 0,
            'total_count' => 0,
            'is_complete' => true,
            'next_cursor' => null,
        ];

        if ($this->duringInventory !== null) {
            ($this->duringInventory)($kind, $cursor);
        }

        return $page;
    }

    public function addDocument(array $document): void
    {
        $this->documents[$document['handle']] = $document;
    }

    public function putInventory(string $kind, string $cursor, array $page): void
    {
        $this->inventoryPages[$kind][$cursor] = $page;
    }

    public function mutate(string $workspaceId, array $payload, string $holder, string $operationId, string $priority = 'lifecycle', ?string $leaseRequestId = null, ?int $expectedFence = null): array
    {
        if (isset($this->receipts[$payload['mutation_id']])) {
            return $this->receipts[$payload['mutation_id']];
        }
        if ($this->failMutation) {
            throw new WikiException('storage_outcome_unknown', 503);
        }
        $this->mutationCalls++;
        $handle = $payload['handle'] ?? 'new-'.$payload['mutation_id'];
        $receipt = ['mutation_id' => $payload['mutation_id'], 'operation' => $payload['operation'], 'status' => 'applied', 'handle' => $handle, 'path' => $payload['path'] ?? $this->documents[$handle]['path'] ?? 'outbox/source.md', 'kind' => $payload['kind'] ?? 'raw', 'revision' => ($payload['expected_revision'] ?? 0) + 1, 'checksum' => isset($payload['content']) ? hash('sha256', $payload['content']) : ($this->documents[$handle]['checksum'] ?? hash('sha256', 'text')), 'deleted' => $payload['operation'] === 'delete'];
        $this->documents[$handle] = $receipt;
        $this->receipts[$payload['mutation_id']] = $receipt;
        if ($this->duringMutation !== null) {
            ($this->duringMutation)();
        }

        return $receipt;
    }
}
