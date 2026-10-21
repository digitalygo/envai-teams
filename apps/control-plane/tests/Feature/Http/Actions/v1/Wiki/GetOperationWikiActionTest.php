<?php

declare(strict_types=1);

use App\Actions\v1\Wiki\GetOperationWikiAction;
use App\Models\Workspace;
use Illuminate\Database\Eloquent\ModelNotFoundException;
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

it('returns latest operation costs while hiding destination and claim', function (): void {
    $operation = WikiFixtures::operation($this->workspace);
    $this->getJson($this->base.'/wiki/operations/'.$operation->id)->assertSuccessful()->assertJsonPath('data.status', 'running')->assertJsonPath('data.usage_cost.scope_status', 'open')->assertJsonMissingPath('data.webhook_url')->assertJsonMissingPath('data.claim_token');
    $this->getJson($this->base.'/wiki/operations/missing')->assertNotFound();
});

it('runs scoped operation lookup without an HTTP request', function (): void {
    auth()->logout();
    $operation = WikiFixtures::operation($this->workspace);

    expect(GetOperationWikiAction::run(collect(), $this->workspace, $operation->id)->is($operation))->toBeTrue()
        ->and(fn () => GetOperationWikiAction::run(collect(), Workspace::factory()->create(), $operation->id))->toThrow(ModelNotFoundException::class);
});
