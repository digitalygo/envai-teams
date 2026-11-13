<?php

declare(strict_types=1);

namespace App\Services\Wiki;

use Closure;
use Generator;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Support\Facades\Http;

class ManagedFilesystem
{
    public function registerScope(string $workspaceId): array
    {
        return $this->request($workspaceId, 'POST', '/scope', ['root_path' => '/workspaces/'.$workspaceId.'/wiki']);
    }

    public function stat(string $workspaceId, string $handle): array
    {
        $result = $this->request($workspaceId, 'GET', '/documents/'.rawurlencode($handle), ['offset' => 0, 'limit' => 8]);
        unset($result['content']);

        return $result;
    }

    public function statPath(string $workspaceId, string $path): ?array
    {
        try {
            $result = $this->request($workspaceId, 'GET', '/documents', ['path' => $path, 'offset' => 0, 'limit' => 8]);
            unset($result['content']);

            return $result;
        } catch (WikiException $error) {
            if ($error->errorCode === 'not_found') {
                return null;
            }
            throw $error;
        }
    }

    public function leaseFence(string $workspaceId, string $resource): int
    {
        $result = $this->request($workspaceId, 'GET', '/leases/resource', ['resource' => $resource]);
        if (! is_int($result['fence'] ?? null)) {
            throw new WikiException('malformed_storage_response', 503);
        }

        return $result['fence'];
    }

    public function read(string $workspaceId, string $handle, ?Closure $assertReadable = null): array
    {
        $offset = 0;
        $content = '';
        $first = null;
        do {
            $assertReadable?->__invoke();
            $result = $this->request($workspaceId, 'GET', '/documents/'.rawurlencode($handle), ['offset' => $offset, 'limit' => 1_048_576]);
            $assertReadable?->__invoke();
            foreach (['handle', 'revision', 'checksum', 'content', 'is_complete', 'total_bytes'] as $field) {
                if (! array_key_exists($field, $result)) {
                    throw new WikiException('malformed_storage_response', 503);
                }
            }
            $first ??= $result;
            if ($result['handle'] !== $handle || $result['revision'] !== $first['revision'] || $result['checksum'] !== $first['checksum']) {
                throw new WikiException('revision_conflict');
            }
            $content .= $result['content'];
            if (! $result['is_complete'] && (! is_int($result['next_offset'] ?? null) || $result['next_offset'] <= $offset)) {
                throw new WikiException('incomplete_storage_read', 503);
            }
            $offset = $result['next_offset'] ?? 0;
        } while (! $result['is_complete']);
        if (strlen($content) !== $first['total_bytes'] || ! hash_equals($first['checksum'], hash('sha256', $content))) {
            throw new WikiException('storage_checksum_mismatch', 503);
        }
        $first['content'] = $content;
        $first['is_complete'] = true;
        $first['next_offset'] = null;

        return $first;
    }

    public function readChunks(string $workspaceId, string $handle, ?Closure $assertReadable = null): Generator
    {
        $offset = 0;
        $first = null;
        $digest = hash_init('sha256');
        $bytes = 0;
        $maxBytes = (int) config('wiki.public_download.max_document_bytes', 1_000_000_000);

        do {
            $assertReadable?->__invoke();
            $result = $this->request($workspaceId, 'GET', '/documents/'.rawurlencode($handle), ['offset' => $offset, 'limit' => 1_048_576]);
            $assertReadable?->__invoke();
            foreach (['handle', 'revision', 'checksum', 'content', 'is_complete', 'total_bytes'] as $field) {
                if (! array_key_exists($field, $result)) {
                    throw new WikiException('malformed_storage_response', 503);
                }
            }
            if (! is_string($result['handle']) || ! is_string($result['checksum']) || ! is_string($result['content']) || ! is_bool($result['is_complete']) || ! is_int($result['total_bytes']) || ! is_int($result['revision'])) {
                throw new WikiException('malformed_storage_response', 503);
            }
            $first ??= $result;
            if ($result['handle'] !== $handle || $result['revision'] !== $first['revision'] || $result['checksum'] !== $first['checksum'] || $result['total_bytes'] !== $first['total_bytes']) {
                throw new WikiException('revision_conflict');
            }
            foreach (str_split($result['content'], 65_536) as $chunk) {
                $assertReadable?->__invoke();
                hash_update($digest, $chunk);
                $bytes += strlen($chunk);
                if ($bytes > $maxBytes || $bytes > $first['total_bytes']) {
                    throw new WikiException('wiki_document_budget_exceeded', 503);
                }
                yield $chunk;
            }
            if (! $result['is_complete'] && (! is_int($result['next_offset'] ?? null) || $result['next_offset'] <= $offset)) {
                throw new WikiException('incomplete_storage_read', 503);
            }
            $offset = $result['next_offset'] ?? 0;
        } while (! $result['is_complete']);

        if ($bytes !== $first['total_bytes'] || ! hash_equals($first['checksum'], hash_final($digest))) {
            throw new WikiException('storage_checksum_mismatch', 503);
        }
        $assertReadable?->__invoke();
    }

    public function receipt(string $workspaceId, string $mutationId): ?array
    {
        try {
            return $this->request($workspaceId, 'GET', '/mutations/'.rawurlencode($mutationId));
        } catch (WikiException $e) {
            if ($e->errorCode === 'not_found') {
                return null;
            }
            throw $e;
        }
    }

    public function fenceMissingCreation(string $workspaceId, string $path, string $leaseRequestId, int $expectedFence, string $holder, string $operationId): void
    {
        $lease = $this->request($workspaceId, 'POST', '/leases/acquire', ['lease_request_id' => $leaseRequestId, 'resource' => 'path:'.$path, 'expected_fence' => $expectedFence, 'holder' => $holder, 'operation_id' => $operationId, 'priority' => 'lifecycle', 'ttl_seconds' => 30]);
        if (($lease['status'] ?? null) !== 'granted' || ! is_array($lease['grant'] ?? null)) {
            throw new WikiException('conversion_pending');
        }
        $this->request($workspaceId, 'POST', '/leases/release', ['grant' => $lease['grant']]);
    }

    public function mutate(string $workspaceId, array $payload, string $holder, string $operationId, string $priority = 'lifecycle', ?string $leaseRequestId = null, ?int $expectedFence = null): array
    {
        $receipt = $this->receipt($workspaceId, $payload['mutation_id']);
        if ($receipt !== null) {
            return $this->validateReceipt($receipt, $payload);
        }
        $resource = ($payload['operation'] ?? null) === 'create' ? 'path:'.$payload['path'] : 'handle:'.$payload['handle'];
        $lease = $this->request($workspaceId, 'POST', '/leases/acquire', [
            'lease_request_id' => $leaseRequestId ?? 'wl_'.hash('sha256', $payload['mutation_id'].'|'.$holder.'|'.$operationId),
            'expected_fence' => $expectedFence ?? $this->leaseFence($workspaceId, $resource),
            'resource' => $resource,
            'holder' => $holder,
            'operation_id' => $operationId,
            'priority' => $priority,
            'ttl_seconds' => (int) config('wiki.ffs.lease_seconds', 30),
        ]);
        if (($lease['status'] ?? null) !== 'granted' || ! is_array($lease['grant'] ?? null)) {
            throw new WikiException('storage_lease_queued', 409);
        }
        try {
            try {
                $receipt = $this->request($workspaceId, 'POST', '/mutations', $payload + ['grant' => $lease['grant']]);
            } catch (WikiException $e) {
                if ($e->status < 500) {
                    throw $e;
                }
                $receipt = $this->receipt($workspaceId, $payload['mutation_id']);
                if ($receipt === null) {
                    throw new WikiException('storage_outcome_unknown', 503);
                }
            }

            return $this->validateReceipt($receipt, $payload);
        } finally {
            try {
                $this->request($workspaceId, 'POST', '/leases/release', ['grant' => $lease['grant']]);
            } catch (WikiException) {
            }
        }
    }

    public function inventory(string $workspaceId, array $filters = []): array
    {
        return $this->request($workspaceId, 'GET', '/inventory', $filters);
    }

    protected function request(string $workspaceId, string $method, string $path, array $payload = []): array
    {
        $base = (string) config('wiki.ffs.base_url');
        $token = (string) config('wiki.ffs.service_token');
        if ($base === '' || $token === '' || ! preg_match('/^[a-zA-Z0-9_-]+$/D', $workspaceId)) {
            throw new WikiException('storage_unavailable', 503);
        }
        $url = rtrim($base, '/').'/v1/managed/'.rawurlencode((string) config('wiki.ffs.namespace', 'envai')).'/'.rawurlencode($workspaceId).$path;
        for ($attempt = 0; ; $attempt++) {
            try {
                $response = Http::withToken($token)->acceptJson()->timeout((int) config('wiki.ffs.timeout', 20))->withOptions(['allow_redirects' => false])->send($method, $url, [$method === 'GET' ? 'query' : 'json' => $payload]);
                if ($method !== 'GET' || ! $response->serverError() || $attempt >= 2) {
                    break;
                }
            } catch (ConnectionException) {
                if ($method !== 'GET' || $attempt >= 2) {
                    throw new WikiException('storage_unavailable', 503);
                }
            }
            usleep(25000 * (2 ** $attempt));
        }
        if (! $response->successful()) {
            $code = $response->json('error.code');
            throw new WikiException(is_string($code) && preg_match('/^[a-z][a-z0-9_]{0,119}$/D', $code) ? $code : 'storage_unavailable', $response->status() >= 500 ? 503 : $response->status());
        }
        $data = $response->json();
        if (! is_array($data)) {
            throw new WikiException('malformed_storage_response', 503);
        }

        return $data;
    }

    private function validateReceipt(array $receipt, array $payload): array
    {
        if (($receipt['mutation_id'] ?? null) !== $payload['mutation_id'] || ($receipt['status'] ?? null) !== 'applied' || ! is_string($receipt['handle'] ?? null) || ! is_int($receipt['revision'] ?? null)) {
            throw new WikiException('malformed_storage_receipt', 503);
        }
        if (isset($payload['handle']) && $payload['handle'] !== $receipt['handle']) {
            throw new WikiException('storage_identity_mismatch', 503);
        }
        if (isset($payload['content']) && ! hash_equals(hash('sha256', $payload['content']), (string) ($receipt['checksum'] ?? ''))) {
            throw new WikiException('idempotency_conflict');
        }
        if (isset($payload['path']) && $payload['path'] !== ($receipt['path'] ?? null)) {
            throw new WikiException('idempotency_conflict');
        }
        if (($payload['operation'] ?? null) === 'delete' && ($receipt['deleted'] ?? null) !== true) {
            throw new WikiException('storage_delete_unconfirmed', 503);
        }

        return $receipt;
    }
}
