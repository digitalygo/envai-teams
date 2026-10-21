<?php

declare(strict_types=1);

use App\Actions\v1\Wiki\RunInboxWikiAction;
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

it('queues RunInbox durably with snapshot batch settings and stable replay', function (): void {
    $url = $this->base.'/wiki/inbox/runs';
    $this->withHeader('Idempotency-Key', 'run1')->postJson($url, ['webhook_url' => 'https://hooks.example/wiki'])->assertAccepted()->assertJsonPath('data.status', 'queued')->assertJsonPath('data.batch_sizes.inbox', 25)->assertJsonPath('data.batch_sizes.outbox', 10);
    $this->withHeader('Idempotency-Key', 'run1')->postJson($url, ['webhook_url' => 'https://hooks.example/wiki'])->assertAccepted();
    expect(WikiOperation::query()->count())->toBe(1);
    $this->withHeader('Idempotency-Key', 'run1')->postJson($url, ['webhook_url' => 'https://hooks.example/changed'])->assertConflict();
    $this->withHeader('Idempotency-Key', 'run2')->postJson($url, ['webhook_url' => 'http://localhost/wiki'])->assertUnprocessable();
    $this->postJson($url, [])->assertUnprocessable();
});

it('runs inbox acceptance from validated data without an HTTP request and preserves idempotency', function (): void {
    auth()->logout();
    WikiFixtures::bindContext($this->workspace, $this->key->id);
    $data = collect(['webhook_url' => 'https://hooks.example/wiki', 'idempotency_key' => 'direct-inbox']);

    $operation = RunInboxWikiAction::run($data, $this->workspace);

    expect($operation)->toBeInstanceOf(WikiOperation::class)
        ->and($operation->kind)->toBe('inbox')
        ->and($operation->workspace_id)->toBe($this->workspace->id)
        ->and($operation->status)->toBe('queued')
        ->and(RunInboxWikiAction::run($data, $this->workspace)->is($operation))->toBeTrue()
        ->and(fn () => RunInboxWikiAction::run($data->merge(['webhook_url' => 'https://hooks.example/changed']), $this->workspace))->toThrow(WikiException::class, 'idempotency conflict');
});

it('keeps the admission key when a different valid project key replays the idempotent run', function (): void {
    $url = $this->base.'/wiki/inbox/runs';
    $operationId = $this->withHeader('Idempotency-Key', 'run-other-key')->postJson($url, ['webhook_url' => 'https://hooks.example/wiki'])->assertAccepted()->json('data.operation_id');
    [, $secondToken] = WikiFixtures::secondKey($this->workspace);
    $this->app['auth']->forgetGuards();
    $this->flushHeaders()->withHeader('X-Envai-Contract-Version', '3')->withToken($secondToken);
    $this->withHeader('Idempotency-Key', 'run-other-key')->postJson($url, ['webhook_url' => 'https://hooks.example/wiki'])->assertAccepted()->assertJsonPath('data.operation_id', $operationId);

    expect(WikiOperation::query()->count())->toBe(1)->and(WikiOperation::query()->findOrFail($operationId)->api_key_id)->toBe($this->key->id);
});
