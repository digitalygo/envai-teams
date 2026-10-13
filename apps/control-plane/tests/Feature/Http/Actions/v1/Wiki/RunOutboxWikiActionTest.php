<?php

declare(strict_types=1);

use App\Models\WikiOperation;
use App\Models\Workspace;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;

beforeEach(function (): void {
    config(['wiki.enabled' => true, 'wiki.source_disk' => 'wiki-test', 'wiki.service_token' => 'testing-service-token']);
    Storage::fake('wiki-test');
    Queue::fake();
    $this->workspace = Workspace::factory()->create();
    $this->actingAs($this->workspace->owner);
    $this->base = '/api/v1/workspaces/'.$this->workspace->id;
});

it('queues RunOutbox durably with snapshot batch settings and stable replay', function (): void {
    $url = $this->base.'/wiki/outbox/runs';
    $this->withHeader('Idempotency-Key', 'run1')->postJson($url, ['webhook_url' => 'https://hooks.example/wiki'])->assertAccepted()->assertJsonPath('data.status', 'queued')->assertJsonPath('data.batch_sizes.inbox', 25)->assertJsonPath('data.batch_sizes.outbox', 10);
    $this->withHeader('Idempotency-Key', 'run1')->postJson($url, ['webhook_url' => 'https://hooks.example/wiki'])->assertAccepted();
    expect(WikiOperation::query()->count())->toBe(1);
    $this->withHeader('Idempotency-Key', 'run1')->postJson($url, ['webhook_url' => 'https://hooks.example/changed'])->assertConflict();
    $this->withHeader('Idempotency-Key', 'run2')->postJson($url, ['webhook_url' => 'http://localhost/wiki'])->assertUnprocessable();
    $this->postJson($url, [])->assertUnprocessable();
});
