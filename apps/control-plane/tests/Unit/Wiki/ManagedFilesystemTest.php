<?php

declare(strict_types=1);

use App\Services\Wiki\ManagedFilesystem;
use App\Services\Wiki\WikiException;
use Illuminate\Support\Facades\Http;

beforeEach(function (): void {
    config(['wiki.ffs.base_url' => 'https://ffs.example', 'wiki.ffs.service_token' => 'service-test-token']);
    Http::preventStrayRequests();
    $this->filesystem = app(ManagedFilesystem::class);
});

it('reassembles exact UTF8 bytes beyond the legacy line limit and verifies checksum', function (): void {
    $content = str_repeat("é source\n", 2000).'end';
    $cut = 9000;
    $meta = ['handle' => 'opaque', 'path' => 'raw/a.md', 'kind' => 'raw', 'revision' => 3, 'checksum' => hash('sha256', $content), 'total_bytes' => strlen($content)];
    Http::fake(['*' => Http::sequence()->push($meta + ['content' => substr($content, 0, $cut), 'offset' => 0, 'next_offset' => $cut, 'is_complete' => false])->push($meta + ['content' => substr($content, $cut), 'offset' => $cut, 'next_offset' => null, 'is_complete' => true])]);
    expect($this->filesystem->read('wsp_test', 'opaque')['content'])->toBe($content);
    Http::assertSentCount(2);
});

it('rejects changed revision malformed truncation and wrong checksums', function (array $body, string $error): void {
    Http::fake(['*' => Http::response($body)]);
    expect(fn () => $this->filesystem->read('wsp_test', 'opaque'))->toThrow(WikiException::class, $error);
})->with([
    [[], 'malformed storage response'],
    [['handle' => 'different', 'revision' => 1, 'checksum' => hash('sha256', 'a'), 'content' => 'a', 'is_complete' => true, 'total_bytes' => 1], 'revision conflict'],
    [['handle' => 'opaque', 'revision' => 1, 'checksum' => hash('sha256', 'a'), 'content' => 'a', 'is_complete' => false, 'next_offset' => 0, 'total_bytes' => 2], 'incomplete storage read'],
    [['handle' => 'opaque', 'revision' => 1, 'checksum' => hash('sha256', 'b'), 'content' => 'a', 'is_complete' => true, 'total_bytes' => 1], 'storage checksum mismatch'],
]);

it('acquires durable lease with expected fence and releases after verified mutation', function (): void {
    $receipt = ['mutation_id' => 'mutation-a', 'status' => 'applied', 'handle' => 'opaque', 'path' => 'inbox/a.md', 'kind' => 'raw', 'revision' => 1, 'checksum' => hash('sha256', 'a'), 'deleted' => false];
    Http::fake(['*' => Http::sequence()->push(['error' => ['code' => 'not_found']], 404)->push(['status' => 'granted', 'grant' => ['fence' => 1, 'holder' => 'worker']])->push($receipt)->push(['released' => true])]);
    $result = $this->filesystem->mutate('wsp_test', ['mutation_id' => 'mutation-a', 'operation' => 'create', 'kind' => 'raw', 'path' => 'inbox/a.md', 'content' => 'a'], 'worker', 'op', 'lifecycle', 'lease-a', 0);
    expect($result)->toBe($receipt);
    Http::assertSent(fn ($request) => str_ends_with($request->url(), '/leases/acquire') && $request['lease_request_id'] === 'lease-a' && $request['expected_fence'] === 0 && $request->hasHeader('Authorization', 'Bearer service-test-token'));
    Http::assertSentCount(4);
});

it('replays receipt without reacquiring and rejects changed semantic content', function (): void {
    $receipt = ['mutation_id' => 'mutation-a', 'status' => 'applied', 'handle' => 'opaque', 'path' => 'inbox/a.md', 'kind' => 'raw', 'revision' => 1, 'checksum' => hash('sha256', 'a'), 'deleted' => false];
    Http::fake(['*' => Http::response($receipt)]);
    $payload = ['mutation_id' => 'mutation-a', 'operation' => 'create', 'kind' => 'raw', 'path' => 'inbox/a.md', 'content' => 'a'];
    expect($this->filesystem->mutate('wsp_test', $payload, 'worker', 'op'))->toBe($receipt);
    expect(fn () => $this->filesystem->mutate('wsp_test', [...$payload, 'content' => 'b'], 'worker', 'op'))->toThrow(WikiException::class, 'idempotency conflict');
    Http::assertSentCount(2);
});

it('reconciles an ambiguous mutation using receipt without resending content', function (): void {
    $receipt = ['mutation_id' => 'mutation-a', 'status' => 'applied', 'handle' => 'opaque', 'path' => 'raw/a.md', 'kind' => 'raw', 'revision' => 2, 'checksum' => hash('sha256', 'a'), 'deleted' => false];
    Http::fake(['*' => Http::sequence()->push(['error' => ['code' => 'not_found']], 404)->push(['status' => 'granted', 'grant' => ['fence' => 1]])->push(['error' => ['code' => 'transient_failure']], 503)->push($receipt)->push(['released' => true])]);
    expect($this->filesystem->mutate('wsp_test', ['mutation_id' => 'mutation-a', 'operation' => 'move', 'handle' => 'opaque', 'path' => 'raw/a.md', 'expected_revision' => 1], 'worker', 'op', 'lifecycle', 'lease-a', 0))->toBe($receipt);
    Http::assertSentCount(5);
});

it('does not mutate while queued and refuses unconfigured storage or unsafe workspace', function (): void {
    Http::fake(['*' => Http::sequence()->push(['error' => ['code' => 'not_found']], 404)->push(['status' => 'queued', 'grant' => null], 202)]);
    expect(fn () => $this->filesystem->mutate('wsp_test', ['mutation_id' => 'm', 'operation' => 'delete', 'handle' => 'h', 'expected_revision' => 1], 'w', 'o', 'lifecycle', 'l', 0))->toThrow(WikiException::class, 'storage lease queued');
    Http::assertSentCount(2);
    expect(fn () => $this->filesystem->stat('../other', 'h'))->toThrow(WikiException::class, 'storage unavailable');
    config(['wiki.ffs.service_token' => null]);
    expect(fn () => $this->filesystem->registerScope('wsp_test'))->toThrow(WikiException::class, 'storage unavailable');
});

it('exposes safe metadata lease resource and inventory structured responses', function (): void {
    Http::fake(['*/scope' => Http::response(['root_path' => '/workspaces/wsp_test/wiki']), '*/leases/resource*' => Http::response(['fence' => 4]), '*/documents/opaque*' => Http::response(['handle' => 'opaque', 'content' => 'secret', 'revision' => 1]), '*/inventory*' => Http::response(['entries' => [], 'is_complete' => true])]);
    expect($this->filesystem->registerScope('wsp_test')['root_path'])->toBe('/workspaces/wsp_test/wiki');
    expect($this->filesystem->leaseFence('wsp_test', 'handle:opaque'))->toBe(4);
    expect($this->filesystem->stat('wsp_test', 'opaque'))->not->toHaveKey('content');
    expect($this->filesystem->inventory('wsp_test')['is_complete'])->toBeTrue();
});

it('resolves path identity without content and distinguishes absence from storage failure', function (): void {
    Http::fake(['*' => Http::sequence()->push(['handle' => 'opaque', 'path' => 'artifacts/a.md', 'revision' => 1, 'content' => 'text'])->push(['error' => ['code' => 'not_found']], 404)->push(['error' => ['code' => 'storage_unavailable']], 503)->push(['error' => ['code' => 'storage_unavailable']], 503)->push(['error' => ['code' => 'storage_unavailable']], 503)]);
    expect($this->filesystem->statPath('wsp_test', 'artifacts/a.md'))->toBe(['handle' => 'opaque', 'path' => 'artifacts/a.md', 'revision' => 1]);
    expect($this->filesystem->statPath('wsp_test', 'artifacts/missing.md'))->toBeNull();
    expect(fn () => $this->filesystem->statPath('wsp_test', 'artifacts/a.md'))->toThrow(WikiException::class, 'storage unavailable');
});

it('retries bounded transient reads and never replays mutations', function (): void {
    Http::fake(['*' => Http::sequence()->push(['error' => ['code' => 'storage_unavailable']], 503)->push(['handle' => 'opaque', 'revision' => 1])->push(['error' => ['code' => 'storage_unavailable']], 503)]);
    expect($this->filesystem->stat('wsp_test', 'opaque')['handle'])->toBe('opaque');
    Http::assertSentCount(2);
    expect(fn () => $this->filesystem->registerScope('wsp_test'))->toThrow(WikiException::class, 'storage unavailable');
    Http::assertSentCount(3);
});

it('streams exact bytes in chunks with repeated lifecycle gates', function (): void {
    $content = str_repeat('wiki ', 30_000);
    $cut = 70_000;
    $meta = ['handle' => 'opaque', 'path' => 'raw/a.md', 'kind' => 'raw', 'revision' => 4, 'checksum' => hash('sha256', $content), 'total_bytes' => strlen($content)];
    Http::fake(['*' => Http::sequence()->push($meta + ['content' => substr($content, 0, $cut), 'offset' => 0, 'next_offset' => $cut, 'is_complete' => false])->push($meta + ['content' => substr($content, $cut), 'offset' => $cut, 'next_offset' => null, 'is_complete' => true])]);
    $gates = 0;
    $chunks = [];

    foreach ($this->filesystem->readChunks('wsp_test', 'opaque', function () use (&$gates): void {
        $gates++;
    }) as $chunk) {
        $chunks[] = $chunk;
    }

    expect(implode('', $chunks))->toBe($content);
    expect(count($chunks))->toBeGreaterThan(2);
    expect($gates)->toBeGreaterThan(count($chunks));
    Http::assertSentCount(2);
});

it('rejects a streaming checksum mismatch and a document over the public budget', function (): void {
    $mismatch = ['handle' => 'opaque', 'path' => 'raw/a.md', 'kind' => 'raw', 'revision' => 1, 'checksum' => hash('sha256', 'b'), 'total_bytes' => 1, 'content' => 'a', 'is_complete' => true];
    $oversized = ['handle' => 'opaque', 'path' => 'raw/a.md', 'kind' => 'raw', 'revision' => 1, 'checksum' => hash('sha256', 'aa'), 'total_bytes' => 2, 'content' => 'aa', 'is_complete' => true];
    Http::fake(['*' => Http::sequence()->push($mismatch)->push($oversized)]);

    expect(fn () => iterator_to_array($this->filesystem->readChunks('wsp_test', 'opaque')))
        ->toThrow(WikiException::class, 'storage checksum mismatch');

    config()->set('wiki.public_download.max_document_bytes', 1);

    expect(fn () => iterator_to_array($this->filesystem->readChunks('wsp_test', 'opaque')))
        ->toThrow(WikiException::class, 'wiki document budget exceeded');
});
