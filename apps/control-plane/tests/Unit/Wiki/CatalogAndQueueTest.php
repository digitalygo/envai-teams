<?php

declare(strict_types=1);

use App\Models\WikiArtifact;
use App\Models\WikiCategory;
use App\Models\WikiCategoryEntry;
use App\Models\WikiOperation;
use App\Models\Workspace;
use App\Services\Wiki\CatalogService;
use App\Services\Wiki\OperationService;
use App\Services\Wiki\SourceStagingService;
use App\Services\Wiki\WikiException;
use Tests\Support\WikiFixtures;

it('enforces atomic queue capacity after idempotency and preserves persisted defaults', function (): void {
    $workspace = Workspace::factory()->create();
    $service = app(OperationService::class);
    config(['wiki.waiting_capacity' => 2, 'wiki.outbox_batch_size' => 10]);
    $first = $service->accept($workspace, 'inbox', 'https://hooks.example/a', 'one', WikiFixtures::context($workspace));
    $service->accept($workspace, 'sync', 'https://hooks.example/b', 'two', WikiFixtures::context($workspace));
    expect($service->accept($workspace, 'inbox', 'https://hooks.example/a', 'one', WikiFixtures::context($workspace))->id)->toBe($first->id);
    expect(fn () => $service->accept($workspace, 'outbox', 'https://hooks.example/c', 'three', WikiFixtures::context($workspace)))->toThrow(WikiException::class, 'The workspace wiki queue is full');
    expect(fn () => $service->accept($workspace, 'other', 'https://hooks.example/c', 'four', WikiFixtures::context($workspace)))->toThrow(WikiException::class);
    config(['wiki.outbox_batch_size' => 99]);
    expect($first->fresh()->inbox_batch_size)->toBe(25)->and($first->fresh()->outbox_batch_size)->toBe(10)->and(WikiOperation::query()->orderBy('queue_sequence')->pluck('queue_sequence')->all())->toBe([1, 2]);
});

it('creates category and first raw atomically and refuses withdrawn resurrection', function (): void {
    $workspace = Workspace::factory()->create();
    $source = WikiFixtures::source($workspace);
    $catalog = app(CatalogService::class);
    expect(fn () => $catalog->createWithRaw($workspace->id, $source->id, ' ', 'description', 'entry'))->toThrow(WikiException::class);
    expect(WikiCategory::query()->count())->toBe(0);
    $category = $catalog->createWithRaw($workspace->id, $source->id, 'Topic', 'Long topic', 'Source');
    expect($catalog->categories($workspace->id, true)['categories'])->toHaveCount(1)->and($catalog->categories($workspace->id)['categories'])->toBe([]);
    $catalog->upsertRaw($workspace->id, $category['category_id'], $source->id, 'Updated');
    expect(WikiCategoryEntry::query()->count())->toBe(1);
    app(SourceStagingService::class)->withdraw($workspace->id, $source->id);
    expect(fn () => $catalog->createWithRaw($workspace->id, $source->id, 'Late', 'Late category', 'Late source'))->toThrow(WikiException::class, 'source withdrawn');
    expect(WikiCategory::query()->count())->toBe(0);
});

it('stores and indexes complete raw descriptions verbatim on create and upsert', function (): void {
    $workspace = Workspace::factory()->create();
    $source = WikiFixtures::source($workspace, ['lifecycle' => 'raw']);
    $catalog = app(CatalogService::class);
    $createdDescription = " \t".str_repeat('分類語', 8001)."\n\n".str_repeat('é', 8001)." \n";
    $category = $catalog->createWithRaw($workspace->id, $source->id, 'Topic', 'Topic details', $createdDescription);
    $created = $catalog->index($workspace->id, $category['category_id'], ['all' => true]);
    expect($created['entries'][0]['description'])->toBe($createdDescription)
        ->and(mb_strlen($createdDescription))->toBeGreaterThan(20000);

    $updatedDescription = "\n\t".str_repeat('語', 24001)."\n\nfinal paragraph  ";
    $catalog->upsertRaw($workspace->id, $category['category_id'], $source->id, $updatedDescription);
    $updated = $catalog->index($workspace->id, $category['category_id'], ['all' => true]);
    expect($updated['entries'][0]['description'])->toBe($updatedDescription)
        ->and(mb_strlen($updatedDescription))->toBeGreaterThan(20000);
});

it('preserves categories with artifact entries and invalidates ordinal pages on withdrawal', function (): void {
    $workspace = Workspace::factory()->create();
    $source = WikiFixtures::source($workspace, ['lifecycle' => 'raw']);
    $catalog = app(CatalogService::class);
    $category = $catalog->createWithRaw($workspace->id, $source->id, 'Topic', 'Topic details', 'Source');
    $artifact = WikiArtifact::query()->create(['workspace_id' => $workspace->id, 'created_by_user_id' => null, 'ffs_handle' => 'artifact-a', 'path' => 'artifacts/a.md', 'revision' => 1, 'checksum' => hash('sha256', 'a')]);
    WikiCategoryEntry::query()->create(['workspace_id' => $workspace->id, 'category_id' => $category['category_id'], 'type' => 'artifact', 'target_id' => $artifact->id, 'canonical_path' => $artifact->path, 'description' => 'Artifact', 'inserted_at' => now()]);
    $index = $catalog->index($workspace->id, $category['category_id'], ['all' => true]);
    expect($index['total_count'])->toBe(2)->and($catalog->index($workspace->id, $category['category_id'], ['type' => 'artifact'])['total_count'])->toBe(1);
    app(SourceStagingService::class)->withdraw($workspace->id, $source->id);
    expect(WikiCategory::query()->count())->toBe(1);
    expect(fn () => $catalog->index($workspace->id, $category['category_id'], ['catalog_revision' => $index['catalog_revision']]))->toThrow(WikiException::class, 'catalog revision changed');
    expect($catalog->index($workspace->id, $category['category_id'], ['all' => true])['total_count'])->toBe(1);
    foreach ([['type' => 'invalid'], ['from' => 2, 'to' => 1], ['all' => true, 'from' => 1]] as $options) {
        expect(fn () => $catalog->index($workspace->id, $category['category_id'], $options))->toThrow(WikiException::class);
    }
});
