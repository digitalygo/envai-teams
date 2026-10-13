<?php

declare(strict_types=1);

use App\Models\AiUsageScope;
use App\Models\WikiArtifact;
use App\Models\WikiCategoryEntry;
use App\Models\Workspace;
use App\Services\Wiki\ArtifactService;
use App\Services\Wiki\CatalogService;
use App\Services\Wiki\ManagedFilesystem;
use App\Services\Wiki\SourceStagingService;
use App\Services\Wiki\WikiException;
use Tests\Support\MemoryManagedFilesystem;
use Tests\Support\WikiFixtures;

beforeEach(function (): void {
    $this->workspace = Workspace::factory()->create();
    $this->actor = WikiFixtures::retrieval($this->workspace);
    $this->filesystem = new MemoryManagedFilesystem;
    app()->instance(ManagedFilesystem::class, $this->filesystem);
    $this->service = app(ArtifactService::class);
    $this->arguments = ['mutation_id' => 'mutation-create', 'operation' => 'create', 'path' => 'artifacts/brief.md', 'payload_hash' => hash('sha256', 'semantic request'), 'expected_checksum' => hash('sha256', 'text'), 'expected_fence' => 0];
});

it('creates artifact with stable identity and verifies independent FFS receipt before projection', function (): void {
    $registration = $this->service->register($this->actor, $this->arguments);
    expect(WikiArtifact::query()->count())->toBe(0)->and($registration['status'])->toBe('queued');
    expect($this->service->register($this->actor, $this->arguments)['artifact_id'])->toBe($registration['artifact_id']);
    $this->filesystem->mutate($this->workspace->id, ['mutation_id' => 'mutation-create', 'operation' => 'create', 'kind' => 'artifact', 'path' => 'artifacts/brief.md', 'content' => 'text'], 'holder', 'turn');
    $artifact = $this->service->project($this->actor, 'mutation-create');
    expect($artifact['artifact_id'])->toBe($registration['artifact_id'])->and($artifact['revision'])->toBe(1);
    expect($this->service->resolve($this->actor, ['path' => 'artifacts/brief.md'])['artifact_id'])->toBe($artifact['artifact_id']);
    expect($this->service->resolve($this->actor, ['ffs_handle' => $artifact['ffs_handle']])['artifact_id'])->toBe($artifact['artifact_id']);
    expect($this->service->mutationStatus($this->actor, 'mutation-create')['status'])->toBe('applied');
    expect(fn () => $this->service->register($this->actor, [...$this->arguments, 'payload_hash' => hash('sha256', 'changed')]))->toThrow(WikiException::class, 'idempotency conflict');
});

it('reconciles receipt after originating turn closes without AI or a new storage mutation', function (): void {
    $registration = $this->service->register($this->actor, $this->arguments);
    $this->filesystem->mutate($this->workspace->id, ['mutation_id' => 'mutation-create', 'operation' => 'create', 'kind' => 'artifact', 'path' => 'artifacts/brief.md', 'content' => 'text'], 'holder', 'turn');
    AiUsageScope::query()->where('origin_type', 'turn')->update(['status' => 'closed', 'close_requested_at' => now()]);
    expect(fn () => $this->service->project($this->actor, 'mutation-create'))->toThrow(WikiException::class, 'invalid retrieval actor');
    expect($this->service->reconcile('mutation-create')['artifact_id'])->toBe($registration['artifact_id']);
    expect($this->filesystem->mutationCalls)->toBe(1);
});

it('does not resurrect a deleted artifact or regress a newer revision on old receipt replay', function (): void {
    $this->service->register($this->actor, $this->arguments);
    $this->filesystem->mutate($this->workspace->id, ['mutation_id' => 'mutation-create', 'operation' => 'create', 'kind' => 'artifact', 'path' => 'artifacts/brief.md', 'content' => 'text'], 'holder', 'turn');
    $artifact = $this->service->project($this->actor, 'mutation-create');
    $outbox = WikiFixtures::actor(WikiFixtures::operation($this->workspace, 'outbox'));
    $delete = ['mutation_id' => 'mutation-delete', 'operation' => 'delete', 'artifact_id' => $artifact['artifact_id'], 'expected_revision' => 1, 'expected_fence' => 1, 'payload_hash' => hash('sha256', 'delete'), 'expected_checksum' => hash('sha256', '')];
    $this->service->register($outbox, $delete);
    $this->filesystem->receipts['mutation-delete'] = ['mutation_id' => 'mutation-delete', 'status' => 'applied', 'handle' => $artifact['ffs_handle'], 'path' => $artifact['path'], 'kind' => 'artifact', 'revision' => 2, 'checksum' => hash('sha256', 'text'), 'deleted' => true];
    expect($this->service->project($outbox, 'mutation-delete')['status'])->toBe('deleted');
    expect($this->service->reconcile('mutation-create'))->toMatchArray(['status' => 'deleted', 'revision' => 2]);
    expect($this->service->register($outbox, $delete)['artifact_id'])->toBe($artifact['artifact_id']);
});

it('requires CAS expected revision enforces roles and rejects namespace escapes', function (): void {
    foreach (['../raw/a.md', 'artifacts/../raw/a.md', 'artifacts//a.md', 'artifacts/'] as $path) {
        expect(fn () => $this->service->register($this->actor, [...$this->arguments, 'path' => $path]))->toThrow(WikiException::class, 'invalid artifact path');
    }
    expect(fn () => $this->service->register($this->actor, [...$this->arguments, 'operation' => 'delete']))->toThrow(WikiException::class, 'forbidden wiki action');
    expect(fn () => $this->service->register($this->actor, [...$this->arguments, 'expected_checksum' => null]))->toThrow(WikiException::class, 'artifact checksum required');
    expect(fn () => $this->service->register($this->actor, [...$this->arguments, 'operation' => 'invalid']))->toThrow(WikiException::class, 'invalid artifact mutation');
    $artifact = WikiArtifact::query()->create(['workspace_id' => $this->workspace->id, 'user_id' => $this->workspace->user_id, 'ffs_handle' => 'existing', 'path' => 'artifacts/existing.md', 'revision' => 2, 'checksum' => hash('sha256', 'text')]);
    expect(fn () => $this->service->register($this->actor, [...$this->arguments, 'operation' => 'update', 'artifact_id' => $artifact->id, 'expected_revision' => 1]))->toThrow(WikiException::class, 'revision conflict');
});

it('renews a lost lease with new request identity bounded across retries', function (): void {
    $first = $this->service->register($this->actor, $this->arguments);
    $second = $this->service->register($this->actor, [...$this->arguments, 'renew_lease' => true, 'expected_fence' => 1]);
    expect($first['lease_request_id'])->not->toBe($second['lease_request_id'])->and($second['expected_fence'])->toBe(1);
    $this->service->register($this->actor, [...$this->arguments, 'renew_lease' => true, 'expected_fence' => 2]);
    expect(fn () => $this->service->register($this->actor, [...$this->arguments, 'renew_lease' => true, 'expected_fence' => 3]))->toThrow(WikiException::class, 'technical attempts exhausted');
});

it('keeps reference requests asynchronous and rejects late category or artifact state changes', function (): void {
    $source = WikiFixtures::source($this->workspace);
    $category = app(CatalogService::class)->createWithRaw($this->workspace->id, $source->id, 'Topic', 'Topic description', 'Source');
    $artifact = WikiArtifact::query()->create(['workspace_id' => $this->workspace->id, 'user_id' => $this->workspace->user_id, 'ffs_handle' => 'existing', 'path' => 'artifacts/existing.md', 'revision' => 1, 'checksum' => hash('sha256', 'text')]);
    $request = ['mutation_id' => 'reference-a', 'artifact_id' => $artifact->id, 'category_id' => $category['category_id'], 'expected_revision' => 1, 'description' => 'Useful'];
    expect($this->service->requestReference($this->actor, $request)['status'])->toBe('queued');
    expect(WikiCategoryEntry::query()->where('type', 'artifact')->count())->toBe(0);
    $this->service->applyReference('reference-a');
    $this->service->applyReference('reference-a');
    expect($this->service->mutationStatus($this->actor, 'reference-a')['status'])->toBe('applied')->and(WikiCategoryEntry::query()->where('type', 'artifact')->count())->toBe(1);
    $entry = WikiCategoryEntry::query()->where('type', 'artifact')->firstOrFail();
    $entry->update(['inserted_at' => now()->subDay()]);
    $insertedAt = $entry->fresh()->inserted_at;
    $this->service->requestReference($this->actor, [...$request, 'mutation_id' => 'reference-description', 'description' => 'New description']);
    $this->service->applyReference('reference-description');
    expect($entry->fresh()->inserted_at->equalTo($insertedAt))->toBeTrue()->and($entry->fresh()->description)->toBe('New description');
    expect(fn () => $this->service->requestReference($this->actor, [...$request, 'description' => 'Changed']))->toThrow(WikiException::class, 'idempotency conflict');
    $this->service->requestReference($this->actor, [...$request, 'mutation_id' => 'reference-b']);
    $artifact->update(['revision' => 2]);
    $this->service->applyReference('reference-b');
    expect($this->service->mutationStatus($this->actor, 'reference-b')['error_code'])->toBe('revision_conflict');
    $outbox = WikiFixtures::actor(WikiFixtures::operation($this->workspace, 'outbox'));
    $this->service->removeReference($outbox, $artifact->id, $category['category_id']);
    $this->service->requestReference($this->actor, [...$request, 'mutation_id' => 'reference-c', 'expected_revision' => 2]);
    app(SourceStagingService::class)->withdraw($this->workspace->id, $source->id);
    $this->service->applyReference('reference-c');
    expect($this->service->mutationStatus($this->actor, 'reference-c')['error_code'])->toBe('category_deleted');
});

it('rejects mismatched receipt revisions and refuses lease renewal over an existing create path', function (): void {
    $this->service->register($this->actor, $this->arguments);
    $receipt = $this->filesystem->mutate($this->workspace->id, ['mutation_id' => 'mutation-create', 'operation' => 'create', 'kind' => 'artifact', 'path' => 'artifacts/brief.md', 'content' => 'text'], 'holder', 'turn');
    $this->filesystem->receipts['mutation-create']['revision'] = 99;
    expect(fn () => $this->service->project($this->actor, 'mutation-create'))->toThrow(WikiException::class, 'storage receipt mismatch');
    expect(WikiArtifact::query()->count())->toBe(0);
    unset($this->filesystem->receipts['mutation-create']);
    expect(fn () => $this->service->register($this->actor, [...$this->arguments, 'renew_lease' => true, 'expected_fence' => 1]))->toThrow(WikiException::class, 'revision conflict');
    $this->filesystem->receipts['mutation-create'] = $receipt;
    expect($this->service->register($this->actor, [...$this->arguments, 'renew_lease' => true, 'expected_fence' => 1])['status'])->toBe('queued');
});
