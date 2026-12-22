<?php

declare(strict_types=1);

use App\Actions\v1\Wiki\GetCategoryIndexWikiAction;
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

it('reads complete deterministic inclusive ranges without provider calls', function (): void {
    $source = WikiFixtures::source($this->workspace, ['lifecycle' => 'raw', 'original_name' => 'catalog-fixture.pdf']);
    $category = app(CatalogService::class)->createWithRaw($this->workspace->id, $source->id, 'Docs', 'Documentation', 'Original');
    $url = $this->base.'/wiki/categories/'.$category['category_id'].'/index';
    $this->getJson($url.'?from=1&to=10')->assertSuccessful()->assertJsonPath('data.total_count', 1)->assertJsonPath('data.actual_range.to', 1)->assertJsonPath('data.entries.0.original_name', 'catalog-fixture.pdf');
    $this->getJson($url.'?all=true')->assertSuccessful()->assertJsonPath('data.is_complete', true);
    $this->getJson($url.'?from=2&to=3')->assertSuccessful()->assertJsonPath('data.actual_range', null);
    $this->getJson($url.'?from=0')->assertUnprocessable();
    $this->getJson($url.'?catalog_revision=0')->assertConflict();
});

it('runs category index retrieval with explicit range data and workspace context', function (): void {
    auth()->logout();
    $source = WikiFixtures::source($this->workspace, ['lifecycle' => 'raw']);
    $category = app(CatalogService::class)->createWithRaw($this->workspace->id, $source->id, 'Docs', 'Documentation', 'Original');

    $result = GetCategoryIndexWikiAction::run(collect(['from' => 1, 'to' => 1]), $this->workspace, $category['category_id']);

    expect($result)->toHaveKey('total_count', 1)->toHaveKey('actual_range', ['from' => 1, 'to' => 1]);
});
