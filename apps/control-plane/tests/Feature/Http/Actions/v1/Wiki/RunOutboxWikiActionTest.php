<?php

declare(strict_types=1);

use App\Actions\v1\Wiki\RunOutboxWikiAction;
use App\Models\WikiOperation;
use App\Services\Wiki\WikiException;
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

it('queues RunOutbox durably with snapshot batch settings and stable replay', function (): void {
    $url = $this->base.'/wiki/outbox/runs';
    $this->withHeader('Idempotency-Key', 'run1')->postJson($url, ['webhook_url' => 'https://hooks.example/wiki'])->assertAccepted()->assertJsonPath('data.status', 'queued')->assertJsonPath('data.batch_sizes.inbox', 25)->assertJsonPath('data.batch_sizes.outbox', 10);
    $this->withHeader('Idempotency-Key', 'run1')->postJson($url, ['webhook_url' => 'https://hooks.example/wiki'])->assertAccepted();
    expect(WikiOperation::query()->count())->toBe(1);
    $this->withHeader('Idempotency-Key', 'run1')->postJson($url, ['webhook_url' => 'https://hooks.example/changed'])->assertConflict();
    $this->withHeader('Idempotency-Key', 'run2')->postJson($url, ['webhook_url' => 'http://localhost/wiki'])->assertUnprocessable();
    $this->postJson($url, [])->assertUnprocessable();
});

it('runs outbox acceptance from validated data without an HTTP request and preserves idempotency', function (): void {
    auth()->logout();
    WikiFixtures::bindContext($this->workspace, $this->key->id);
    $data = collect(['webhook_url' => 'https://hooks.example/wiki', 'idempotency_key' => 'direct-outbox']);

    $operation = RunOutboxWikiAction::run($data, $this->workspace);

    expect($operation)->toBeInstanceOf(WikiOperation::class)
        ->and($operation->kind)->toBe('outbox')
        ->and($operation->workspace_id)->toBe($this->workspace->id)
        ->and($operation->status)->toBe('queued')
        ->and(RunOutboxWikiAction::run($data, $this->workspace)->is($operation))->toBeTrue()
        ->and(fn () => RunOutboxWikiAction::run($data->merge(['webhook_url' => 'https://hooks.example/changed']), $this->workspace))->toThrow(WikiException::class, 'idempotency conflict');
});
