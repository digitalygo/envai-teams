<?php

declare(strict_types=1);

use App\Models\Workspace;
use App\Services\Wiki\CatalogService;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;
use Tests\Support\WikiFixtures;

beforeEach(function (): void {
    config(['wiki.enabled' => true, 'wiki.source_disk' => 'wiki-test', 'wiki.service_token' => 'testing-service-token']);
    Storage::fake('wiki-test');
    Queue::fake();
    $this->workspace = Workspace::factory()->create();
    $this->actingAs($this->workspace->owner);
    $this->base = '/api/v1/workspaces/'.$this->workspace->id;
});

it('hides pending and withdrawn RAW catalog categories from public listing', function (): void {
    $source = WikiFixtures::source($this->workspace);
    $category = app(CatalogService::class)->createWithRaw($this->workspace->id, $source->id, 'Docs', 'Documentation', 'Original');
    $this->getJson($this->base.'/wiki/categories')->assertSuccessful()->assertJsonCount(0, 'data.categories');
    $source->update(['lifecycle' => 'raw']);
    $this->getJson($this->base.'/wiki/categories')->assertSuccessful()->assertJsonPath('data.categories.0.category_id', $category['category_id']);
});
