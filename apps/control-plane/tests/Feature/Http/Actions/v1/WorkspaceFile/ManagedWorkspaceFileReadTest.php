<?php

declare(strict_types=1);

use App\Models\AiInvocation;
use App\Models\FileConversionJob;
use App\Models\User;
use App\Models\WikiArtifact;
use App\Models\WikiCategoryEntry;
use App\Models\WikiOperation;
use App\Models\WikiWorkspaceState;
use App\Models\Workspace;
use App\Services\FakeFilesystem\WorkspaceFileService;
use App\Services\Tenancy\ProjectContext;
use App\Services\Wiki\ManagedFilesystem;
use App\Services\Wiki\WikiException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Str;
use Tests\Support\MemoryManagedFilesystem;
use Tests\Support\WikiFixtures;

beforeEach(function (): void {
    config()->set('wiki.enabled', true);
    config()->set('envai.fake_filesystem.api_url', 'http://vfs.test');
    config()->set('wiki.public_listing.page_size', 250);
    config()->set('wiki.public_listing.max_entries', 10000);
    config()->set('wiki.public_listing.max_pages', 50);
    config()->set('wiki.public_listing.max_bytes', 8 * 1024 * 1024);
    config()->set('wiki.public_listing.max_document_bytes', 8 * 1024 * 1024);
    config()->set('wiki.public_listing.max_seconds', 30.0);
    $this->filesystem = new MemoryManagedFilesystem;
    app()->instance(ManagedFilesystem::class, $this->filesystem);
    Http::preventStrayRequests();
});

function managedWikiDocument(string $path, string $content, string $kind = 'raw', array $overrides = []): array
{
    return array_merge([
        'handle' => 'doc-'.substr(hash('sha256', $path), 0, 20),
        'path' => $path,
        'kind' => $kind,
        'revision' => 1,
        'checksum' => hash('sha256', $content),
        'content' => $content,
        'total_bytes' => strlen($content),
        'offset' => 0,
        'next_offset' => null,
        'is_complete' => true,
    ], $overrides);
}

function managedWikiSource(Workspace $workspace, MemoryManagedFilesystem $filesystem, string $lifecycle = 'raw', string $content = '# Managed', array $overrides = [], string $physicalFolder = 'raw'): WikiSourceLike
{
    $source = WikiFixtures::source($workspace, array_merge([
        'lifecycle' => $lifecycle,
        'conversion_status' => 'completed',
        'indexing_status' => $lifecycle === 'raw' ? 'processed' : 'pending',
    ], $overrides));
    $document = managedWikiDocument($physicalFolder.'/'.$source->id.'.md', $content);
    $source->update([
        'canonical_raw_path' => 'raw/'.$source->id.'.md',
        'ffs_handle' => $document['handle'],
        'ffs_revision' => $document['revision'],
        'ffs_checksum' => $document['checksum'],
    ]);
    $filesystem->addDocument($document);

    return new WikiSourceLike($source->fresh(), $document);
}

function managedWikiArtifact(Workspace $workspace, MemoryManagedFilesystem $filesystem, string $content = '# Artifact', array $overrides = []): WikiArtifactLike
{
    $id = 'wart_'.Str::ulid();
    $path = 'artifacts/'.$id.'.md';
    $document = managedWikiDocument($path, $content, 'artifact');
    $artifact = WikiArtifact::query()->create(array_merge([
        'id' => $id,
        'workspace_id' => $workspace->getKey(),
        'created_by_user_id' => null,
        'ffs_handle' => $document['handle'],
        'path' => $path,
        'status' => 'live',
        'revision' => $document['revision'],
        'checksum' => $document['checksum'],
    ], $overrides));
    $filesystem->addDocument($document);

    return new WikiArtifactLike($artifact, $document);
}

function managedWikiInventoryPage(MemoryManagedFilesystem $filesystem, string $kind, string $cursor, array $documents, int $revision = 1, ?int $totalCount = null, bool $complete = true, ?string $nextCursor = null): void
{
    $filesystem->putInventory($kind, $cursor, [
        'entries' => $documents,
        'inventory_revision' => $revision,
        'examined_count' => count($documents),
        'total_count' => $totalCount ?? count($documents),
        'is_complete' => $complete,
        'next_cursor' => $nextCursor,
    ]);
}

function managedWikiContext(Workspace $workspace): void
{
    [$key] = WikiFixtures::key($workspace);
    WikiFixtures::bindContext($workspace, $key->getKey());
}

function managedWikiGet(object $test, User $user, Workspace $workspace, string $path)
{
    return $test->actingAs($user)
        ->withHeaders(['X-Envai-Project-Id' => $workspace->project_id])
        ->getJson('/api/v1/workspaces/'.$workspace->getKey().'/files?path='.urlencode($path));
}

function managedWikiDownload(object $test, User $user, Workspace $workspace, string $path)
{
    return $test->actingAs($user)
        ->withHeaders(['X-Envai-Project-Id' => $workspace->project_id])
        ->get('/api/v1/workspaces/'.$workspace->getKey().'/files/download?path='.urlencode($path));
}

function managedWikiRawRows(Workspace $workspace, int $count): array
{
    [$key] = WikiFixtures::key($workspace);
    $now = now();
    $rows = [];
    $documents = [];

    for ($i = 0; $i < $count; $i++) {
        $id = 'wsrc_'.Str::ulid();
        $path = 'raw/'.$id.'.md';
        $handle = 'doc-'.$id;
        $checksum = hash('sha256', 'x');
        $rows[] = [
            'id' => $id,
            'workspace_id' => $workspace->getKey(),
            'project_id' => $workspace->project_id,
            'api_key_id' => $key->getKey(),
            'created_by_user_id' => null,
            'original_name' => 'source-'.$i.'.md',
            'mime_type' => 'text/markdown',
            'byte_size' => 1,
            'original_sha256' => $checksum,
            'storage_disk' => 'wiki-test',
            'storage_key' => 'wiki-originals/'.$workspace->project_id.'/'.$workspace->getKey().'/'.$id.'/original',
            'canonical_raw_path' => $path,
            'lifecycle' => 'raw',
            'source_revision' => 1,
            'conversion_status' => 'completed',
            'indexing_status' => 'processed',
            'ffs_handle' => $handle,
            'ffs_revision' => 1,
            'ffs_checksum' => $checksum,
            'metadata' => json_encode([]),
            'created_at' => $now,
            'updated_at' => $now,
        ];
        $documents[] = [
            'handle' => $handle,
            'path' => $path,
            'kind' => 'raw',
            'revision' => 1,
            'checksum' => $checksum,
            'total_bytes' => 1,
        ];
    }

    DB::table('wiki_sources')->insert($rows);

    return $documents;
}

final class WikiSourceLike
{
    public function __construct(public object $source, public array $document) {}

    public function __get(string $name): mixed
    {
        return $this->source->{$name};
    }
}

final class WikiArtifactLike
{
    public function __construct(public WikiArtifact $artifact, public array $document) {}

    public function __get(string $name): mixed
    {
        return $this->artifact->{$name};
    }
}

it('projects the three managed wiki folders without storage reads, paid work or artificial turns', function (): void {
    [$user, $workspace] = WikiFixtures::humanTenant();

    $response = managedWikiGet($this, $user, $workspace, '/wiki');

    $response
        ->assertOk()
        ->assertJsonPath('data.path', 'wiki')
        ->assertJsonPath('data.name', 'wiki')
        ->assertJsonPath('data.type', 'directory')
        ->assertJsonCount(3, 'data.entries');

    $entries = $response->json('data.entries');

    expect(array_column($entries, 'name'))->toBe(['artifacts', 'outbox', 'raw']);
    expect(array_column($entries, 'type'))->toBe(['directory', 'directory', 'directory']);
    expect(array_column($entries, 'size'))->toBe([0, 0, 0]);
    expect($this->filesystem->inventoryRequests)->toBe([]);
    expect(AiInvocation::query()->count())->toBe(0);
    expect(WikiOperation::query()->count())->toBe(0);
    expect(DB::table('execution_turn_journal')->count())->toBe(0);
    Http::assertNothingSent();
});

function fakeManagedInventoryFailure(mixed $body, int $status): void
{
    config()->set('wiki.ffs.base_url', 'http://vfs.test');
    config()->set('wiki.ffs.namespace', 'envai');
    config()->set('wiki.ffs.service_token', 'test-ffs-token');
    app()->instance(ManagedFilesystem::class, new ManagedFilesystem);
    Http::fake(['http://vfs.test/v1/managed/envai/*/inventory*' => Http::response($body, $status)]);
}

it('opens empty managed wiki folders before the storage scope is registered', function (): void {
    [$user, $workspace] = WikiFixtures::humanTenant();
    fakeManagedInventoryFailure(['error' => ['code' => 'not_found', 'message' => 'scope not found']], 404);

    managedWikiGet($this, $user, $workspace, '/wiki/raw')
        ->assertOk()
        ->assertJsonPath('data.path', 'wiki/raw')
        ->assertJsonPath('data.entries', [])
        ->assertJsonPath('data.wiki_sources', []);

    managedWikiGet($this, $user, $workspace, '/wiki/artifacts')
        ->assertOk()
        ->assertJsonPath('data.path', 'wiki/artifacts')
        ->assertJsonPath('data.entries', []);

    $pending = WikiFixtures::source($workspace, [
        'lifecycle' => 'uploaded',
        'conversion_status' => 'queued',
        'indexing_status' => 'pending_conversion',
        'ffs_handle' => null,
        'ffs_revision' => null,
        'ffs_checksum' => null,
    ]);

    managedWikiGet($this, $user, $workspace, '/wiki/raw')
        ->assertOk()
        ->assertJsonPath('data.entries', [])
        ->assertJsonCount(1, 'data.wiki_sources')
        ->assertJsonPath('data.wiki_sources.0.file_id', $pending->id)
        ->assertJsonPath('data.wiki_sources.0.path', null);

    managedWikiGet($this, $user, $workspace, '/wiki/'.$pending->canonical_raw_path)
        ->assertNotFound()
        ->assertJsonPath('error.type', 'source_unavailable');

    Http::assertSentCount(3);
});

it('keeps a missing managed inventory visible when the catalog has readable content', function (): void {
    [$user, $workspace] = WikiFixtures::humanTenant();
    managedWikiSource($workspace, $this->filesystem);
    managedWikiArtifact($workspace, $this->filesystem);
    fakeManagedInventoryFailure(['error' => ['code' => 'not_found', 'message' => 'scope not found']], 404);

    foreach (['raw', 'artifacts'] as $folder) {
        managedWikiGet($this, $user, $workspace, '/wiki/'.$folder)
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found');
    }

    Http::assertSentCount(2);
});

it('does not treat a missing storage API route as an unregistered wiki scope', function (): void {
    [$user, $workspace] = WikiFixtures::humanTenant();
    fakeManagedInventoryFailure('404 page not found', 404);

    managedWikiGet($this, $user, $workspace, '/wiki/raw')
        ->assertNotFound()
        ->assertJsonPath('error.type', 'storage_unavailable');

    Http::assertSentCount(1);
});

it('lists raw sources with functional metadata and real file descriptors only for non-withdrawn RAW', function (): void {
    [$user, $workspace] = WikiFixtures::humanTenant();
    $raw = managedWikiSource($workspace, $this->filesystem, 'raw', '# Raw');
    $pending = managedWikiSource($workspace, $this->filesystem, 'uploaded', 'pending', [
        'conversion_status' => 'running',
        'indexing_status' => 'pending_conversion',
    ]);
    $withdrawn = managedWikiSource($workspace, $this->filesystem, 'raw', '# Withdrawn', ['withdrawn_at' => now()]);
    $outbox = managedWikiSource($workspace, $this->filesystem, 'outbox', '# Outbox', ['withdrawn_at' => now()]);
    $deleted = managedWikiSource($workspace, $this->filesystem, 'deleted', '# Deleted', ['withdrawn_at' => now()]);
    FileConversionJob::query()->create([
        'file_id' => $pending->id,
        'status' => 'running',
        'converter' => 'native',
        'converter_version' => '1',
        'mutation_id' => 'conversion-pending',
        'error_code' => 'provider response: private body',
        'next_retry_at' => now()->addMinute(),
        'metadata' => ['technical_retry_exhausted' => false],
    ]);
    managedWikiInventoryPage($this->filesystem, 'raw', '', [$raw->document]);

    $response = managedWikiGet($this, $user, $workspace, '/wiki/raw');

    $response
        ->assertOk()
        ->assertJsonCount(2, 'data.wiki_sources')
        ->assertJsonCount(1, 'data.entries');

    $ids = array_column($response->json('data.wiki_sources'), 'file_id');
    expect($ids)->toContain($raw->id)->toContain($pending->id);
    expect($ids)->not->toContain($withdrawn->id)
        ->not->toContain($outbox->id)
        ->not->toContain($deleted->id);

    $pendingMetadata = collect($response->json('data.wiki_sources'))->firstWhere('file_id', $pending->id);
    expect($pendingMetadata['conversion']['error_code'])->toBe('conversion_failed');
    expect($pendingMetadata['conversion']['recoverable'])->toBeTrue();
    expect($pendingMetadata['conversion']['next_retry_at'])->not->toBeNull();
    expect($pendingMetadata['path'])->toBeNull();
    expect($pendingMetadata['canonical_raw_path'])->toBeNull();

    $rawMetadata = collect($response->json('data.wiki_sources'))->firstWhere('file_id', $raw->id);
    expect($rawMetadata['original_name'])->toBe('source.md');
    expect($rawMetadata['byte_size'])->toBe(4);
    expect($rawMetadata['lifecycle'])->toBe('raw');
    expect($rawMetadata['source_revision'])->toBe(1);
    expect($rawMetadata['conversion']['status'])->toBe('completed');
    expect($rawMetadata['indexing']['status'])->toBe('processed');
    expect($rawMetadata['canonical_raw_path'])->toBe($raw->canonical_raw_path);
    expect($rawMetadata['created_at'])->not->toBeNull();
    expect($rawMetadata['updated_at'])->not->toBeNull();

    foreach (['billing', 'usage_cost', 'status_url', 'workspace_id', 'project_id', 'api_key_id', 'created_by_user_id', 'ffs_handle', 'ffs_checksum', 'storage_key'] as $internal) {
        expect($rawMetadata)->not->toHaveKey($internal);
    }

    $entry = $response->json('data.entries.0');
    expect($entry['path'])->toBe($raw->canonical_raw_path);
    expect($entry['name'])->toBe(basename($raw->canonical_raw_path));
    expect($entry['type'])->toBe('file');
    expect($entry['size'])->toBe(strlen('# Raw'));
    expect($entry['mime_type'])->toBe('text/markdown');
    expect($entry['wiki'])->toMatchArray([
        'kind' => 'source',
        'id' => $raw->id,
        'revision' => 1,
        'status' => 'raw',
    ]);
    expect($entry['wiki'])->toHaveKeys(['created_at', 'updated_at']);
    expect($entry)->not->toHaveKey('content');
    Http::assertNothingSent();
});

it('lists only metadata before any converted inbox source has been published', function (): void {
    [$user, $workspace] = WikiFixtures::humanTenant();
    $inbox = managedWikiSource($workspace, $this->filesystem, 'inbox', physicalFolder: 'inbox');
    managedWikiInventoryPage($this->filesystem, 'raw', '', [$inbox->document]);

    managedWikiGet($this, $user, $workspace, '/wiki/raw')
        ->assertOk()
        ->assertJsonPath('data.entries', [])
        ->assertJsonCount(1, 'data.wiki_sources')
        ->assertJsonPath('data.wiki_sources.0.file_id', $inbox->id)
        ->assertJsonPath('data.wiki_sources.0.lifecycle', 'inbox')
        ->assertJsonPath('data.wiki_sources.0.path', null)
        ->assertJsonPath('data.wiki_sources.0.canonical_raw_path', null);

    foreach ([$inbox->document['path'], $inbox->canonical_raw_path] as $path) {
        managedWikiGet($this, $user, $workspace, '/wiki/'.$path)->assertNotFound();
        managedWikiDownload($this, $user, $workspace, '/wiki/'.$path)->assertNotFound();
    }
    Http::assertNothingSent();
});

it('counts inbox and outbox documents across inventory pages without making them public RAW', function (): void {
    [$user, $workspace] = WikiFixtures::humanTenant();
    $inbox = managedWikiSource($workspace, $this->filesystem, 'inbox', physicalFolder: 'inbox');
    $raw = managedWikiSource($workspace, $this->filesystem, 'raw');
    $outbox = managedWikiSource($workspace, $this->filesystem, 'outbox', overrides: ['withdrawn_at' => now()], physicalFolder: 'outbox');
    $orphan = managedWikiDocument('raw/orphan.md', '# Unbound');
    managedWikiInventoryPage($this->filesystem, 'raw', '', [$inbox->document, $raw->document], 4, 4, false, 'page-2');
    managedWikiInventoryPage($this->filesystem, 'raw', 'page-2', [$outbox->document, $orphan], 4, 4);

    $response = managedWikiGet($this, $user, $workspace, '/wiki/raw')
        ->assertOk()
        ->assertJsonCount(1, 'data.entries')
        ->assertJsonPath('data.entries.0.path', $raw->canonical_raw_path)
        ->assertJsonCount(2, 'data.wiki_sources');
    expect(array_column($response->json('data.wiki_sources'), 'file_id'))->toContain($inbox->id)->toContain($raw->id)->not->toContain($outbox->id);
    expect($this->filesystem->inventoryRequests)->toHaveCount(2);

    managedWikiGet($this, $user, $workspace, '/wiki/'.$outbox->document['path'])->assertNotFound();
    managedWikiDownload($this, $user, $workspace, '/wiki/'.$outbox->document['path'])->assertNotFound();
    Http::assertNothingSent();
});

it('lists mixed raw, pending inbox and unindexed failed conversion sources while keeping published raw readable', function (): void {
    [$user, $workspace] = WikiFixtures::humanTenant();
    $raw = managedWikiSource($workspace, $this->filesystem, 'raw', '# Healthy Raw');
    $inbox = managedWikiSource($workspace, $this->filesystem, 'inbox', '# Pending Inbox', physicalFolder: 'inbox');
    $failed = WikiFixtures::source($workspace, [
        'original_name' => 'broken.pdf',
        'mime_type' => 'application/pdf',
        'lifecycle' => 'uploaded',
        'conversion_status' => 'failed',
        'indexing_status' => 'failed',
        'ffs_handle' => null,
        'ffs_revision' => null,
        'ffs_checksum' => null,
    ]);
    FileConversionJob::query()->create([
        'file_id' => $failed->id,
        'status' => 'failed',
        'converter' => 'mistral_ocr',
        'converter_version' => '1',
        'mutation_id' => 'conversion-failed',
        'error_code' => 'conversion_failed',
        'next_retry_at' => null,
        'metadata' => ['technical_retry_exhausted' => true],
    ]);
    managedWikiInventoryPage($this->filesystem, 'raw', '', [$inbox->document, $raw->document]);

    $response = managedWikiGet($this, $user, $workspace, '/wiki/raw')
        ->assertOk()
        ->assertJsonCount(1, 'data.entries')
        ->assertJsonPath('data.entries.0.path', $raw->canonical_raw_path)
        ->assertJsonPath('data.entries.0.wiki.id', $raw->id)
        ->assertJsonPath('data.entries.0.wiki.status', 'raw')
        ->assertJsonCount(3, 'data.wiki_sources');

    $sources = collect($response->json('data.wiki_sources'))->keyBy('file_id');
    expect($sources->keys()->all())->toContain($raw->id, $inbox->id, $failed->id);
    expect($sources[$raw->id])->toMatchArray([
        'lifecycle' => 'raw',
        'path' => $raw->canonical_raw_path,
        'canonical_raw_path' => $raw->canonical_raw_path,
        'conversion' => [
            'status' => 'completed',
            'error_code' => null,
            'recoverable' => false,
            'next_retry_at' => null,
        ],
        'indexing' => ['status' => 'processed'],
    ]);
    expect($sources[$inbox->id])->toMatchArray([
        'lifecycle' => 'inbox',
        'path' => null,
        'canonical_raw_path' => null,
        'conversion' => [
            'status' => 'completed',
            'error_code' => null,
            'recoverable' => false,
            'next_retry_at' => null,
        ],
        'indexing' => ['status' => 'pending'],
    ]);
    expect($sources[$failed->id])->toMatchArray([
        'lifecycle' => 'uploaded',
        'path' => null,
        'canonical_raw_path' => null,
        'conversion' => [
            'status' => 'failed',
            'error_code' => 'conversion_failed',
            'recoverable' => false,
            'next_retry_at' => null,
        ],
        'indexing' => ['status' => 'failed'],
    ]);

    managedWikiGet($this, $user, $workspace, '/wiki/'.$raw->canonical_raw_path)
        ->assertOk()
        ->assertJsonPath('data.content', '# Healthy Raw')
        ->assertJsonPath('data.wiki.id', $raw->id)
        ->assertJsonPath('data.wiki.status', 'raw');

    foreach ([$inbox->document['path'], $inbox->canonical_raw_path, $failed->canonical_raw_path] as $unreadablePath) {
        managedWikiGet($this, $user, $workspace, '/wiki/'.$unreadablePath)
            ->assertNotFound()
            ->assertJsonPath('error.type', 'source_unavailable');
    }

    Http::assertNothingSent();
});

it('enforces completeness, uniqueness, validity and entry budgets for hidden inventory rows', function (string $scenario, int $status, string $error): void {
    [$user, $workspace] = WikiFixtures::humanTenant();
    $inbox = managedWikiSource($workspace, $this->filesystem, 'inbox', physicalFolder: 'inbox');
    $rows = match ($scenario) {
        'malformed' => [array_replace($inbox->document, ['path' => 'inbox/../other.md'])],
        'wrong_kind' => [array_replace($inbox->document, ['kind' => 'artifact'])],
        'duplicate' => [$inbox->document],
        'missing' => [],
        'budget' => [managedWikiDocument('outbox/second.md', '# Hidden')],
    };
    if ($scenario === 'budget') {
        config()->set('wiki.public_listing.max_entries', 1);
    }
    managedWikiInventoryPage($this->filesystem, 'raw', '', [$inbox->document], 4, 2, false, 'page-2');
    managedWikiInventoryPage($this->filesystem, 'raw', 'page-2', $rows, 4, 2);

    managedWikiGet($this, $user, $workspace, '/wiki/raw')
        ->assertStatus($status)
        ->assertJsonPath('error.type', $error)
        ->assertJsonMissingPath('data.entries');
    Http::assertNothingSent();
})->with([
    ['malformed', 503, 'malformed_storage_response'],
    ['wrong_kind', 503, 'malformed_storage_response'],
    ['duplicate', 409, 'inventory_cursor_conflict'],
    ['missing', 503, 'incomplete_inventory'],
    ['budget', 503, 'wiki_listing_budget_exceeded'],
]);

it('fails closed when a published source is bound to a nonpublic document', function (string $folder, bool $corruptCanonicalPath): void {
    [$user, $workspace] = WikiFixtures::humanTenant();
    $source = managedWikiSource($workspace, $this->filesystem, 'raw', physicalFolder: $folder);
    if ($corruptCanonicalPath) {
        $source->source->update(['canonical_raw_path' => $source->document['path']]);
    }
    managedWikiInventoryPage($this->filesystem, 'raw', '', [$source->document]);

    managedWikiGet($this, $user, $workspace, '/wiki/raw')
        ->assertServiceUnavailable()
        ->assertJsonPath('error.type', 'storage_identity_mismatch')
        ->assertJsonMissingPath('data.wiki_sources');
    Http::assertNothingSent();
})->with(['inbox', 'outbox'])->with([true, false]);

it('does not accept a raw lifecycle namespace in artifact inventory', function (): void {
    [$user, $workspace] = WikiFixtures::humanTenant();
    managedWikiInventoryPage($this->filesystem, 'artifact', '', [managedWikiDocument('inbox/wrong.md', '# Wrong', 'artifact')]);

    managedWikiGet($this, $user, $workspace, '/wiki/artifacts')
        ->assertServiceUnavailable()
        ->assertJsonPath('error.type', 'malformed_storage_response');
    Http::assertNothingSent();
});

it('keeps listings authoritative for sources from other clients and scoped to the workspace', function (): void {
    [$user, $workspace] = WikiFixtures::humanTenant();
    [, $foreignWorkspace] = WikiFixtures::humanTenant();
    $source = managedWikiSource($workspace, $this->filesystem);
    $foreign = managedWikiSource($foreignWorkspace, $this->filesystem);
    managedWikiInventoryPage($this->filesystem, 'raw', '', [$source->document, $foreign->document], 5, 2);

    $response = managedWikiGet($this, $user, $workspace, '/wiki/raw');

    $response->assertOk()->assertJsonCount(1, 'data.wiki_sources')->assertJsonCount(1, 'data.entries');
    $ids = array_column($response->json('data.wiki_sources'), 'file_id');
    expect($ids)->toBe([$source->id]);
    expect($response->json('data.entries.0.wiki.id'))->toBe($source->id);

    managedWikiGet($this, $user, $workspace, '/wiki/'.$foreign->canonical_raw_path)
        ->assertStatus(404)
        ->assertJsonPath('error.type', 'source_unavailable');
    Http::assertNothingSent();
});

it('lists all live artifacts across internal pages independently of the catalog', function (): void {
    config()->set('wiki.public_listing.page_size', 2);
    [$user, $workspace] = WikiFixtures::humanTenant();
    $first = managedWikiArtifact($workspace, $this->filesystem, '# First');
    $second = managedWikiArtifact($workspace, $this->filesystem, '# Second');
    $third = managedWikiArtifact($workspace, $this->filesystem, '# Third');
    managedWikiArtifact($workspace, $this->filesystem, '# Deleted', ['status' => 'deleted']);
    managedWikiInventoryPage($this->filesystem, 'artifact', '', [$first->document, $second->document], 7, 3, false, 'page-2');
    managedWikiInventoryPage($this->filesystem, 'artifact', 'page-2', [$third->document], 7, 3, true, null);

    $response = managedWikiGet($this, $user, $workspace, '/wiki/artifacts');

    $response->assertOk()->assertJsonCount(3, 'data.entries');
    expect(WikiCategoryEntry::query()->count())->toBe(0);
    expect($this->filesystem->inventoryRequests)->toHaveCount(2);
    expect($response->json('data.entries.0.wiki.kind'))->toBe('artifact');
    expect($response->json('data.entries.0.wiki.status'))->toBe('live');
    expect($response->json('data.entries.0.wiki.revision'))->toBe(1);
    expect($response->json('data.entries.0.size'))->toBeInt();
    Http::assertNothingSent();
});

it('returns only lifecycle metadata for the outbox and never reads managed storage', function (): void {
    [$user, $workspace] = WikiFixtures::humanTenant();
    managedWikiSource($workspace, $this->filesystem, 'outbox', '# Outbox', ['withdrawn_at' => now()]);
    managedWikiSource($workspace, $this->filesystem, 'deleting', '# Deleting', ['withdrawn_at' => now()]);
    managedWikiSource($workspace, $this->filesystem, 'deleted', '# Deleted', ['withdrawn_at' => now()]);

    $response = managedWikiGet($this, $user, $workspace, '/wiki/outbox');

    $response->assertOk()->assertJsonCount(2, 'data.wiki_sources')->assertJsonCount(0, 'data.entries');
    $states = array_column($response->json('data.wiki_sources'), 'lifecycle');
    expect($states)->toContain('outbox')->toContain('deleting')->not->toContain('deleted');
    expect($response->json('data.wiki_sources.0.path'))->toBeNull();
    expect($response->json('data.wiki_sources.0.canonical_raw_path'))->toBeNull();
    expect($this->filesystem->inventoryRequests)->toBe([]);
    Http::assertNothingSent();
});

it('reads canonical raw and artifact markdown and refuses pending, retired and tombstone paths', function (): void {
    [$user, $workspace] = WikiFixtures::humanTenant();
    $raw = managedWikiSource($workspace, $this->filesystem, 'raw', '# Raw content');
    $pending = managedWikiSource($workspace, $this->filesystem, 'uploaded', 'pending');
    $outbox = managedWikiSource($workspace, $this->filesystem, 'outbox', '# Outbox', ['withdrawn_at' => now()]);
    $artifact = managedWikiArtifact($workspace, $this->filesystem, '# Artifact content');
    $deletedArtifact = managedWikiArtifact($workspace, $this->filesystem, '# Gone', ['status' => 'deleted']);

    $rawResponse = managedWikiGet($this, $user, $workspace, '/wiki/'.$raw->canonical_raw_path);
    $rawResponse
        ->assertOk()
        ->assertJsonPath('data.content', '# Raw content')
        ->assertJsonPath('data.wiki.kind', 'source')
        ->assertJsonPath('data.wiki.id', $raw->id)
        ->assertJsonPath('data.wiki.revision', 1)
        ->assertJsonPath('data.wiki.status', 'raw')
        ->assertJsonPath('data.size', strlen('# Raw content'));

    $artifactResponse = managedWikiGet($this, $user, $workspace, '/wiki/'.$artifact->path);
    $artifactResponse
        ->assertOk()
        ->assertJsonPath('data.content', '# Artifact content')
        ->assertJsonPath('data.wiki.kind', 'artifact')
        ->assertJsonPath('data.wiki.id', $artifact->id)
        ->assertJsonPath('data.wiki.status', 'live');

    foreach ([
        '/wiki/inbox/'.$pending->id.'.md',
        '/wiki/outbox/'.$outbox->id.'.md',
        '/wiki/'.$pending->canonical_raw_path,
        '/wiki/'.$outbox->canonical_raw_path,
    ] as $path) {
        managedWikiGet($this, $user, $workspace, $path)
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'source_unavailable');
    }

    managedWikiGet($this, $user, $workspace, '/wiki/'.$deletedArtifact->path)
        ->assertStatus(404)
        ->assertJsonPath('error.type', 'artifact_unavailable');

    managedWikiContext($workspace);
    expect(fn () => app(WorkspaceFileService::class)->index($workspace->getKey(), '/wiki/raw/../escape.md'))
        ->toThrow(WikiException::class, 'source unavailable');
    Http::assertNothingSent();
});

it('streams managed downloads with private no-store headers and safe attachment names', function (): void {
    [$user, $workspace] = WikiFixtures::humanTenant();
    $content = str_repeat('w', 70_000);
    $raw = managedWikiSource($workspace, $this->filesystem, 'raw', $content);

    $response = managedWikiDownload($this, $user, $workspace, '/wiki/'.$raw->canonical_raw_path);

    $response
        ->assertOk()
        ->assertHeader('Content-Type', 'text/markdown; charset=utf-8')
        ->assertHeader('Content-Length', (string) strlen($content))
        ->assertHeader('X-Content-Type-Options', 'nosniff');
    expect($response->headers->get('Cache-Control'))->toContain('no-store')->toContain('private');
    expect($response->headers->get('Content-Disposition'))->toContain('attachment; filename=');
    expect($response->streamedContent())->toBe($content);
    Http::assertNothingSent();
});

it('streams a managed document larger than the JSON budget with bounded verified chunks', function (): void {
    [$user, $workspace] = WikiFixtures::humanTenant();
    $source = managedWikiSource($workspace, $this->filesystem);
    $chunk = str_repeat('x', 1_048_576);
    $expected = hash_init('sha256');
    for ($i = 0; $i < 65; $i++) {
        hash_update($expected, $chunk);
    }
    $checksum = hash_final($expected);
    $size = 65 * strlen($chunk);
    $source->source->update(['ffs_checksum' => $checksum]);
    $document = array_merge($source->document, ['checksum' => $checksum, 'total_bytes' => $size]);
    $filesystem = new class($document, $chunk, $workspace->getKey()) extends ManagedFilesystem
    {
        public int $requests = 0;

        public function __construct(private array $document, private string $chunk, private string $workspaceId) {}

        protected function request(string $workspaceId, string $method, string $path, array $payload = []): array
        {
            expect($method)->toBe('GET');
            expect($path)->toBe('/documents/'.rawurlencode($this->document['handle']));
            expect($workspaceId)->toBe($this->workspaceId);
            $offset = $payload['offset'];
            if ($payload['limit'] === 8) {
                return $this->document;
            }
            expect($payload['limit'])->toBe(1_048_576);
            expect($offset)->toBe($this->requests * 1_048_576);
            $this->requests++;

            return array_merge($this->document, [
                'content' => $this->chunk,
                'next_offset' => $this->requests < 65 ? $offset + 1_048_576 : null,
                'is_complete' => $this->requests === 65,
            ]);
        }
    };
    app()->instance(ManagedFilesystem::class, $filesystem);
    config()->set('wiki.public_listing.max_document_bytes', 64 * 1024 * 1024);
    $path = '/wiki/'.$source->canonical_raw_path;

    managedWikiGet($this, $user, $workspace, $path)->assertStatus(503)->assertJsonPath('error.type', 'wiki_listing_budget_exceeded');
    $response = managedWikiDownload($this, $user, $workspace, $path);
    $response->assertOk()->assertHeader('Content-Type', 'text/markdown; charset=utf-8')->assertHeader('Content-Length', (string) $size)->assertHeader('X-Content-Type-Options', 'nosniff');
    expect($response->headers->get('Cache-Control'))->toContain('private')->toContain('no-store');
    $digest = hash_init('sha256');
    $bytes = 0;
    ob_start(function (string $data) use ($digest, &$bytes): string {
        $bytes += strlen($data);
        hash_update($digest, $data);

        return '';
    }, 65_536);
    try {
        $response->baseResponse->sendContent();
    } finally {
        ob_end_flush();
    }
    expect($bytes)->toBe($size);
    expect(hash_final($digest))->toBe($checksum);
    expect($filesystem->requests)->toBe(65);
    Http::assertNothingSent();
});

it('rejects downloads over the independent download budget before streaming', function (): void {
    [$user, $workspace] = WikiFixtures::humanTenant();
    $source = managedWikiSource($workspace, $this->filesystem);
    $this->filesystem->addDocument(array_merge($source->document, ['total_bytes' => 1_000_000_001]));
    managedWikiDownload($this, $user, $workspace, '/wiki/'.$source->canonical_raw_path)
        ->assertStatus(503)->assertJsonPath('error.type', 'wiki_listing_budget_exceeded');
    Http::assertNothingSent();
});

it('fails a full content read when withdrawal races the storage read', function (): void {
    [$user, $workspace] = WikiFixtures::humanTenant();
    $source = managedWikiSource($workspace, $this->filesystem, 'raw', '# Race');
    managedWikiContext($workspace);
    $this->filesystem->duringFullRead = fn () => DB::table('wiki_sources')->where('id', $source->id)->update(['lifecycle' => 'outbox', 'withdrawn_at' => now()]);

    expect(fn () => app(WorkspaceFileService::class)->index($workspace->getKey(), '/wiki/'.$source->canonical_raw_path))
        ->toThrow(WikiException::class, 'source unavailable');
    Http::assertNothingSent();
});

it('fails a streaming download after the first chunk when withdrawal races the stream', function (): void {
    [$user, $workspace] = WikiFixtures::humanTenant();
    $source = managedWikiSource($workspace, $this->filesystem, 'raw', str_repeat('x', 80_000));
    managedWikiContext($workspace);
    $this->filesystem->duringRead = fn () => DB::table('wiki_sources')->where('id', $source->id)->update(['lifecycle' => 'outbox', 'withdrawn_at' => now()]);
    $result = app(WorkspaceFileService::class)->download($workspace->getKey(), '/wiki/'.$source->canonical_raw_path);
    $chunks = $result['chunks'];

    expect(strlen($chunks->current()))->toBe(65_536);
    expect(fn () => $chunks->next())->toThrow(WikiException::class, 'source unavailable');
    Http::assertNothingSent();
});

it('cuts managed reads and streams when an ancestor is tombstoned', function (string $parent, string $kind, string $mode): void {
    [, $workspace] = WikiFixtures::humanTenant();
    $document = $kind === 'source'
        ? managedWikiSource($workspace, $this->filesystem, 'raw', str_repeat('x', 80_000))
        : managedWikiArtifact($workspace, $this->filesystem, str_repeat('x', 80_000));
    $path = '/wiki/'.($kind === 'source' ? $document->canonical_raw_path : $document->path);
    $table = match ($parent) {
        'workspace' => 'workspaces',
        'project' => 'projects',
        'company' => 'companies',
    };
    $id = match ($parent) {
        'workspace' => $workspace->getKey(),
        'project' => $workspace->project_id,
        'company' => $workspace->project->company_id,
    };
    $cut = fn () => DB::table($table)->where('id', $id)->update(['deleted_at' => now()]);
    managedWikiContext($workspace);
    $service = app(WorkspaceFileService::class);

    if ($mode === 'read') {
        $this->filesystem->duringFullRead = $cut;
        expect(fn () => $service->index($workspace->getKey(), $path))
            ->toThrow(WikiException::class, 'forbidden scope');
    } elseif ($mode === 'stream') {
        $this->filesystem->duringRead = $cut;
        $chunks = $service->download($workspace->getKey(), $path)['chunks'];
        expect(strlen($chunks->current()))->toBe(65_536);
        expect(fn () => $chunks->next())->toThrow(WikiException::class, 'forbidden scope');
    } else {
        $chunks = $service->download($workspace->getKey(), $path)['chunks'];
        if ($mode === 'stream_before') {
            $cut();
        } else {
            $this->filesystem->duringFullRead = $cut;
        }
        expect(fn () => $chunks->current())->toThrow(WikiException::class, 'forbidden scope');
    }

    expect(DB::table($kind === 'source' ? 'wiki_sources' : 'wiki_artifacts')->where('id', $document->id)->value($kind === 'source' ? 'lifecycle' : 'status'))
        ->toBe($kind === 'source' ? 'raw' : 'live');
    Http::assertNothingSent();
})->with(['workspace', 'project', 'company'])->with(['source', 'artifact'])->with(['read', 'stream', 'stream_before', 'stream_storage']);

it('cuts an inventory when an ancestor is tombstoned during storage access', function (string $parent): void {
    [, $workspace] = WikiFixtures::humanTenant();
    $source = managedWikiSource($workspace, $this->filesystem);
    managedWikiInventoryPage($this->filesystem, 'raw', '', [$source->document]);
    $table = match ($parent) {
        'workspace' => 'workspaces',
        'project' => 'projects',
        'company' => 'companies',
    };
    $id = match ($parent) {
        'workspace' => $workspace->getKey(),
        'project' => $workspace->project_id,
        'company' => $workspace->project->company_id,
    };
    managedWikiContext($workspace);
    $this->filesystem->duringInventory = fn () => DB::table($table)->where('id', $id)->update(['deleted_at' => now()]);

    expect(fn () => app(WorkspaceFileService::class)->index($workspace->getKey(), '/wiki/raw'))
        ->toThrow(WikiException::class, 'forbidden scope');
    expect(DB::table('wiki_sources')->where('id', $source->id)->value('lifecycle'))->toBe('raw');
    Http::assertNothingSent();
})->with(['workspace', 'project', 'company']);

it('rejects stale FFS identity before exposing listings or file content', function (array $override, string $error): void {
    [$user, $workspace] = WikiFixtures::humanTenant();
    $source = managedWikiSource($workspace, $this->filesystem, 'raw', '# Identity');
    $document = array_merge($source->document, $override);
    $this->filesystem->addDocument($document);
    managedWikiInventoryPage($this->filesystem, 'raw', '', [$document]);

    managedWikiGet($this, $user, $workspace, '/wiki/'.$source->canonical_raw_path)
        ->assertStatus($error === 'revision_conflict' ? 409 : 503)
        ->assertJsonPath('error.type', $error);
    Http::assertNothingSent();
})->with([
    [['checksum' => hash('sha256', 'changed')], 'storage_checksum_mismatch'],
    [['revision' => 2], 'revision_conflict'],
    [['path' => 'raw/other.md'], 'storage_identity_mismatch'],
]);

it('rejects a checksum mismatch and a missing artifact projection without a partial listing', function (): void {
    [$user, $workspace] = WikiFixtures::humanTenant();
    $source = managedWikiSource($workspace, $this->filesystem, 'raw', '# Raw');
    DB::table('wiki_sources')->where('id', $source->id)->update(['ffs_checksum' => hash('sha256', 'changed')]);
    managedWikiInventoryPage($this->filesystem, 'raw', '', [$source->document]);

    managedWikiGet($this, $user, $workspace, '/wiki/raw')
        ->assertStatus(503)
        ->assertJsonPath('error.type', 'storage_checksum_mismatch');

    $artifact = managedWikiArtifact($workspace, $this->filesystem);
    managedWikiInventoryPage($this->filesystem, 'artifact', '', [], 3, 1, true, null);

    managedWikiGet($this, $user, $workspace, '/wiki/artifacts')
        ->assertStatus(503)
        ->assertJsonPath('error.type', 'incomplete_inventory');
    expect($artifact->status)->toBe('live');
    Http::assertNothingSent();
});

it('rejects inventory revision drift and repeated cursors without a partial response', function (): void {
    [$user, $workspace] = WikiFixtures::humanTenant();
    $source = managedWikiSource($workspace, $this->filesystem);
    WikiWorkspaceState::query()->create(['workspace_id' => $workspace->getKey(), 'catalog_revision' => 1]);
    managedWikiInventoryPage($this->filesystem, 'raw', '', [$source->document], 1, 1, false, 'page-2');
    managedWikiInventoryPage($this->filesystem, 'raw', 'page-2', [], 2, 1, true, null);
    $this->filesystem->duringInventory = fn (string $kind, string $cursor) => $cursor === ''
        ? WikiWorkspaceState::query()->whereKey($workspace->getKey())->increment('catalog_revision')
        : null;

    managedWikiGet($this, $user, $workspace, '/wiki/raw')
        ->assertStatus(409)
        ->assertJsonPath('error.type', 'revision_conflict');

    WikiWorkspaceState::query()->whereKey($workspace->getKey())->update(['catalog_revision' => 0]);
    $this->filesystem->duringInventory = null;
    managedWikiInventoryPage($this->filesystem, 'raw', '', [$source->document], 4, 1, false, 'same');
    managedWikiInventoryPage($this->filesystem, 'raw', 'same', [], 4, 1, false, 'same');

    managedWikiGet($this, $user, $workspace, '/wiki/raw')
        ->assertStatus(409)
        ->assertJsonPath('error.type', 'inventory_cursor_conflict');
    Http::assertNothingSent();
});

it('fails closed when entry, page, byte, document or time budgets are exceeded', function (string $setting, int|float $value): void {
    [$user, $workspace] = WikiFixtures::humanTenant();
    $first = managedWikiSource($workspace, $this->filesystem);
    $second = managedWikiSource($workspace, $this->filesystem, 'raw', '# Second');
    managedWikiInventoryPage($this->filesystem, 'raw', '', [$first->document, $second->document]);
    config()->set('wiki.public_listing.page_size', 1);
    config()->set('wiki.public_listing.'.$setting, $value);
    $path = $setting === 'max_document_bytes' ? '/wiki/'.$first->canonical_raw_path : '/wiki/raw';

    managedWikiGet($this, $user, $workspace, $path)
        ->assertStatus(503)
        ->assertJsonPath('error.type', 'wiki_listing_budget_exceeded');
    Http::assertNothingSent();
})->with([
    ['max_entries', 1],
    ['max_pages', 1],
    ['max_bytes', 1],
    ['max_document_bytes', 1],
    ['max_seconds', 0.0],
]);

it('returns a complete listing beyond five hundred sources across database and inventory pages', function (): void {
    config()->set('wiki.public_listing.page_size', 250);
    [$user, $workspace] = WikiFixtures::humanTenant();
    $documents = managedWikiRawRows($workspace, 501);
    managedWikiInventoryPage($this->filesystem, 'raw', '', array_slice($documents, 0, 300), 9, 501, false, 'page-2');
    managedWikiInventoryPage($this->filesystem, 'raw', 'page-2', array_slice($documents, 300), 9, 501, true, null);

    $response = managedWikiGet($this, $user, $workspace, '/wiki/raw');

    $response
        ->assertOk()
        ->assertJsonCount(501, 'data.wiki_sources')
        ->assertJsonCount(501, 'data.entries');
    expect($this->filesystem->inventoryRequests)->toHaveCount(2);
    Http::assertNothingSent();
});

it('rejects disabled wiki reads and mismatched project context without ordinary filesystem fallback', function (): void {
    [$user, $workspace] = WikiFixtures::humanTenant();
    config()->set('wiki.enabled', false);

    managedWikiGet($this, $user, $workspace, '/wiki')
        ->assertStatus(403)
        ->assertJsonPath('error.type', 'wiki_disabled');

    config()->set('wiki.enabled', true);
    managedWikiContext($workspace);
    app()->instance(ProjectContext::class, ProjectContext::forJob('prj_other', null, null));

    expect(fn () => app(WorkspaceFileService::class)->index($workspace->getKey(), '/wiki'))
        ->toThrow(WikiException::class, 'forbidden scope');
    Http::assertNothingSent();
});
