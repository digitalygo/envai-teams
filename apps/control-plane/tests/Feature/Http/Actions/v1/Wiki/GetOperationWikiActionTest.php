<?php

declare(strict_types=1);

use App\Models\Workspace;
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

it('returns latest operation costs while hiding destination and claim', function (): void {
    $operation = WikiFixtures::operation($this->workspace);
    $this->getJson($this->base.'/wiki/operations/'.$operation->id)->assertSuccessful()->assertJsonPath('data.status', 'running')->assertJsonPath('data.usage_cost.scope_status', 'open')->assertJsonMissingPath('data.webhook_url')->assertJsonMissingPath('data.claim_token');
    $this->getJson($this->base.'/wiki/operations/missing')->assertNotFound();
});
