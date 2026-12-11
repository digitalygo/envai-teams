<?php

declare(strict_types=1);

use App\Actions\v1\Wiki\StageSourceWikiAction;
use App\Models\WikiSource;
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

it('withdraws immediately and deduplicates without jobs or wiki events', function (): void {
    $source = WikiFixtures::source($this->workspace);
    $category = app(CatalogService::class)->createWithRaw($this->workspace->id, $source->id, 'Docs', 'Documentation', 'Original');
    $this->postJson($this->base.'/wiki/outbox/files', ['file_id' => $source->id])->assertSuccessful()->assertJsonPath('data.lifecycle', 'outbox')->assertJsonPath('data.indexing.status', 'withdrawn');
    $revision = $source->fresh()->source_revision;
    $this->postJson($this->base.'/wiki/outbox/files', ['file_id' => $source->id])->assertSuccessful()->assertJsonPath('data.source_revision', $revision);
    $this->assertDatabaseMissing('wiki_categories', ['id' => $category['category_id']]);
    $this->assertDatabaseCount('wiki_webhook_events', 0);
    Queue::assertNothingPushed();
    $this->postJson($this->base.'/wiki/outbox/files', [])->assertUnprocessable();
});

it('runs source withdrawal from validated data without an HTTP request', function (): void {
    auth()->logout();
    $source = WikiFixtures::source($this->workspace, ['lifecycle' => 'raw']);
    $data = collect(['file_id' => $source->id]);

    $withdrawn = StageSourceWikiAction::run($data, $this->workspace);

    expect($withdrawn)->toBeInstanceOf(WikiSource::class)
        ->and($withdrawn->lifecycle)->toBe('outbox')
        ->and($withdrawn->withdrawn_at)->not->toBeNull()
        ->and(StageSourceWikiAction::run($data, $this->workspace)->source_revision)->toBe($withdrawn->source_revision);
});
