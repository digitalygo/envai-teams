<?php

declare(strict_types=1);

namespace Tests\Support;

use App\Services\Wiki\ManagedFilesystem;
use App\Services\Wiki\WikiException;
use Closure;

class MemoryManagedFilesystem extends ManagedFilesystem
{
    public array $receipts = [];

    public array $documents = [];

    public int $mutationCalls = 0;

    public ?Closure $duringMutation = null;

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
        return $this->documents[$handle] ?? ['handle' => $handle, 'revision' => 1, 'checksum' => hash('sha256', 'text')];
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
