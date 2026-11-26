<?php

declare(strict_types=1);

use App\Actions\v1\Wiki\ListCategoriesWikiAction;
use App\Models\Workspace;
use App\Services\Wiki\CatalogService;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;
use Tests\Support\WikiFixtures;

beforeEach(function (): void {
    config(['wiki.enabled' => true, 'wiki.source_disk' => 'wiki-test', 'wiki.service_token' => 'testing-service-token']);
    Storage::fake('wiki-test');
    Queue::fake();
    $tenant = WikiFixtures::tenant();
    $this->workspace = $tenant['workspace'];
    $this->key = $tenant['key'];
    $this->token = $tenant['token'];
    $this->withToken($this->token);
    $this->base = '/api/v1/workspaces/'.$this->workspace->id;
});

it('hides pending and withdrawn RAW catalog categories from public listing', function (): void {
    $source = WikiFixtures::source($this->workspace);
    $category = app(CatalogService::class)->createWithRaw($this->workspace->id, $source->id, 'Docs', 'Documentation', 'Original');
    $this->getJson($this->base.'/wiki/categories')->assertSuccessful()->assertJsonCount(0, 'data.categories');
    $source->update(['lifecycle' => 'raw']);
    $this->getJson($this->base.'/wiki/categories')->assertSuccessful()->assertJsonPath('data.categories.0.category_id', $category['category_id']);
});

it('runs category listing with explicit workspace context and no HTTP request', function (): void {
    auth()->logout();
    $source = WikiFixtures::source($this->workspace, ['lifecycle' => 'raw']);
    $category = app(CatalogService::class)->createWithRaw($this->workspace->id, $source->id, 'Docs', 'Documentation', 'Original');

    $result = ListCategoriesWikiAction::run(collect(), $this->workspace);

    expect($result['categories'][0]['category_id'])->toBe($category['category_id'])
        ->and(ListCategoriesWikiAction::run(collect(), Workspace::factory()->create())['categories'])->toBe([]);
});
