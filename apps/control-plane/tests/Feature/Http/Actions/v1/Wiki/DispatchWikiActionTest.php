<?php

declare(strict_types=1);

use App\Actions\v1\Wiki\DispatchWikiAction;
use App\Models\Chat;
use App\Services\Wiki\CatalogService;
use App\Services\Wiki\ManagedFilesystem;
use App\Services\Wiki\SourceStagingService;
use App\Services\Wiki\WikiException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;
use Tests\Support\MemoryManagedFilesystem;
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

it('requires configured service authentication current actor and known action', function (): void {
    $operation = WikiFixtures::operation($this->workspace);
    $actor = WikiFixtures::actor($operation);
    $body = ['project_id' => $actor->projectId, 'api_key_id' => $actor->apiKeyId, 'workspace_id' => $actor->workspaceId, 'actor' => $actor->proof, 'action' => 'list_categories', 'arguments' => []];
    $this->postJson('/api/v1/internal/wiki/dispatch', $body)->assertForbidden();
    $this->withToken('testing-service-token')->postJson('/api/v1/internal/wiki/dispatch', $body)->assertSuccessful();
    $this->withToken('testing-service-token')->postJson('/api/v1/internal/wiki/dispatch', [...$body, 'action' => 'missing'])->assertUnprocessable();
    $operation->update(['lease_expires_at' => now()->subMinute()]);
    $this->withToken('testing-service-token')->postJson('/api/v1/internal/wiki/dispatch', $body)->assertConflict()->assertJsonPath('error.code', 'lease_lost');
});

it('executes managed inbox catalog source confirmation and terminal dispatch with current claims', function (): void {
    $filesystem = new MemoryManagedFilesystem;
    app()->instance(ManagedFilesystem::class, $filesystem);
    $source = WikiFixtures::source($this->workspace);
    $operation = WikiFixtures::operation($this->workspace);
    $assignment = WikiFixtures::assign($operation, $source);
    $actor = WikiFixtures::actor($operation);
    $call = fn (string $action, array $arguments = []) => $this->withToken('testing-service-token')->postJson('/api/v1/internal/wiki/dispatch', ['project_id' => $actor->projectId, 'api_key_id' => $actor->apiKeyId, 'workspace_id' => $actor->workspaceId, 'actor' => $actor->proof, 'action' => $action, 'arguments' => $arguments]);
    $call('resolve_source', ['file_id' => $source->id])->assertSuccessful();
    $created = $call('create_category_with_raw', ['file_id' => $source->id, 'name' => 'Topic', 'description' => 'Topic description', 'entry_description' => 'Source'])->assertSuccessful()->json('data');
    $call('upsert_raw_reference', ['file_id' => $source->id, 'category_id' => $created['category_id'], 'description' => 'Updated source'])->assertSuccessful();
    $call('confirm_inbox_file', ['path' => $assignment->assigned_path])->assertSuccessful()->assertJsonPath('data.status', 'succeeded');
    $call('get_category_index', ['category_id' => $created['category_id'], 'all' => true])->assertSuccessful()->assertJsonPath('data.total_count', 1);
    $call('finish_operation', ['status' => 'completed', 'phases' => ['inbox' => ['status' => 'completed']]])->assertSuccessful()->assertJsonPath('data.status', 'completed');
    $call('finish_operation', ['status' => 'completed', 'phases' => ['inbox' => ['status' => 'completed']]])->assertSuccessful();
});

it('dispatches retrieval CAS projection and queued reference updates with proof bound to one chat', function (): void {
    $filesystem = new MemoryManagedFilesystem;
    app()->instance(ManagedFilesystem::class, $filesystem);
    $source = WikiFixtures::source($this->workspace, ['lifecycle' => 'raw']);
    $category = app(CatalogService::class)->createWithRaw($this->workspace->id, $source->id, 'Topic', 'Topic details', 'Source');
    $actor = WikiFixtures::retrieval($this->workspace);
    $call = fn (string $action, array $arguments = []) => $this->withToken('testing-service-token')->postJson('/api/v1/internal/wiki/dispatch', ['project_id' => $actor->projectId, 'api_key_id' => $actor->apiKeyId, 'workspace_id' => $actor->workspaceId, 'actor' => $actor->proof, 'action' => $action, 'arguments' => $arguments]);
    $arguments = ['mutation_id' => 'dispatch-artifact', 'operation' => 'create', 'artifact_id' => '', 'expected_revision' => 0, 'path' => 'artifacts/dispatch.md', 'expected_fence' => 0, 'payload_hash' => hash('sha256', 'payload'), 'expected_checksum' => hash('sha256', 'text')];
    $created = $call('register_artifact_mutation', $arguments)->assertSuccessful()->json('data');
    $filesystem->mutate($this->workspace->id, ['mutation_id' => 'dispatch-artifact', 'operation' => 'create', 'kind' => 'artifact', 'path' => 'artifacts/dispatch.md', 'content' => 'text'], 'holder', 'turn');
    $call('project_artifact', ['mutation_id' => 'dispatch-artifact'])->assertSuccessful();
    $call('resolve_artifact', ['artifact_id' => $created['artifact_id']])->assertSuccessful();
    $call('request_artifact_reference', ['mutation_id' => 'dispatch-reference', 'artifact_id' => $created['artifact_id'], 'category_id' => $category['category_id'], 'expected_revision' => 1, 'description' => 'Artifact'])->assertSuccessful()->assertJsonPath('data.status', 'queued');
    $call('mutation_status', ['mutation_id' => 'dispatch-reference'])->assertSuccessful();
    $call('remove_artifact_reference', ['artifact_id' => $created['artifact_id'], 'category_id' => $category['category_id']])->assertForbidden();
    $otherChat = Chat::factory()->create(['workspace_id' => $this->workspace->id, 'project_id' => $this->workspace->project_id, 'created_by_user_id' => null]);
    $body = ['project_id' => $actor->projectId, 'api_key_id' => $actor->apiKeyId, 'workspace_id' => $actor->workspaceId, 'actor' => [...$actor->proof, 'chat_id' => $otherChat->id], 'action' => 'list_categories', 'arguments' => []];
    $this->withToken('testing-service-token')->postJson('/api/v1/internal/wiki/dispatch', $body)->assertForbidden();
});

it('dispatches outbox confirmation only after withdrawal and denies classification reassignment', function (): void {
    $filesystem = new MemoryManagedFilesystem;
    app()->instance(ManagedFilesystem::class, $filesystem);
    $source = WikiFixtures::source($this->workspace);
    Storage::disk('wiki-test')->put($source->storage_key, 'text');
    $operation = WikiFixtures::operation($this->workspace, 'outbox');
    WikiFixtures::assign($operation, $source);
    app(SourceStagingService::class)->withdraw($this->workspace->id, $source->id);
    $actor = WikiFixtures::actor($operation);
    $call = fn (string $action, array $arguments = []) => $this->withToken('testing-service-token')->postJson('/api/v1/internal/wiki/dispatch', ['project_id' => $actor->projectId, 'api_key_id' => $actor->apiKeyId, 'workspace_id' => $actor->workspaceId, 'actor' => $actor->proof, 'action' => $action, 'arguments' => $arguments]);
    $call('remove_artifact_reference', ['artifact_id' => 'absent', 'category_id' => 'absent'])->assertSuccessful();
    $call('confirm_outbox_file', ['file_id' => $source->id])->assertSuccessful()->assertJsonPath('data.status', 'succeeded');
    $call('confirm_outbox_file', [])->assertUnprocessable();
});

it('accepts exact Go artifact update and delete envelopes with unused empty fields', function (): void {
    $filesystem = new MemoryManagedFilesystem;
    app()->instance(ManagedFilesystem::class, $filesystem);
    $actor = WikiFixtures::retrieval($this->workspace);
    $call = function (string $action, array $arguments) use (&$actor) {
        return $this->withToken('testing-service-token')->postJson('/api/v1/internal/wiki/dispatch', ['project_id' => $actor->projectId, 'api_key_id' => $actor->apiKeyId, 'workspace_id' => $actor->workspaceId, 'actor' => $actor->proof, 'action' => $action, 'arguments' => $arguments]);
    };
    $base = ['mutation_id' => 'go-create', 'operation' => 'create', 'artifact_id' => '', 'path' => 'artifacts/go.md', 'expected_revision' => 0, 'expected_fence' => 0, 'payload_hash' => hash('sha256', 'create'), 'expected_checksum' => hash('sha256', 'initial')];
    $created = $call('register_artifact_mutation', $base)->assertSuccessful()->json('data');
    $receipt = $filesystem->mutate($this->workspace->id, ['mutation_id' => 'go-create', 'operation' => 'create', 'kind' => 'artifact', 'path' => 'artifacts/go.md', 'content' => 'initial'], 'holder', 'turn');
    $call('project_artifact', ['mutation_id' => 'go-create'])->assertSuccessful();
    $update = ['mutation_id' => 'go-update', 'operation' => 'update', 'artifact_id' => $created['artifact_id'], 'path' => '', 'expected_revision' => 1, 'expected_fence' => 1, 'payload_hash' => hash('sha256', 'update'), 'expected_checksum' => hash('sha256', 'nonempty updated artifact')];
    $call('register_artifact_mutation', $update)->assertSuccessful();
    $filesystem->mutate($this->workspace->id, ['mutation_id' => 'go-update', 'operation' => 'update', 'kind' => 'artifact', 'handle' => $receipt['handle'], 'expected_revision' => 1, 'content' => 'nonempty updated artifact'], 'holder', 'turn');
    $call('project_artifact', ['mutation_id' => 'go-update'])->assertSuccessful()->assertJsonPath('data.revision', 2);
    $actor = WikiFixtures::actor(WikiFixtures::operation($this->workspace, 'outbox'));
    $delete = ['mutation_id' => 'go-delete', 'operation' => 'delete', 'artifact_id' => $created['artifact_id'], 'path' => '', 'expected_revision' => 2, 'expected_fence' => 2, 'payload_hash' => hash('sha256', 'delete')];
    $call('register_artifact_mutation', $delete)->assertSuccessful()->assertJsonPath('data.expected_checksum', hash('sha256', 'nonempty updated artifact'));
    $filesystem->mutate($this->workspace->id, ['mutation_id' => 'go-delete', 'operation' => 'delete', 'kind' => 'artifact', 'handle' => $receipt['handle'], 'expected_revision' => 2], 'holder', 'turn');
    $call('project_artifact', ['mutation_id' => 'go-delete'])->assertSuccessful()->assertJsonPath('data.status', 'deleted');
    $call('register_artifact_mutation', $delete)->assertSuccessful();
});

it('rejects expired or superseded retrieval owner claims before any catalog mutation', function (): void {
    $actor = WikiFixtures::retrieval($this->workspace);
    $body = ['project_id' => $actor->projectId, 'api_key_id' => $actor->apiKeyId, 'workspace_id' => $actor->workspaceId, 'actor' => $actor->proof, 'action' => 'list_categories', 'arguments' => (object) []];
    $this->withToken('testing-service-token')->postJson('/api/v1/internal/wiki/dispatch', $body)->assertSuccessful();
    $this->withToken('testing-service-token')->postJson('/api/v1/internal/wiki/dispatch', [...$body, 'actor' => [...$actor->proof, 'fence' => 2]])->assertForbidden();
    DB::table('execution_turn_journal')->where('turn_id', $actor->proof['turn_id'])->update(['lease_expires_at' => now()->subSecond()]);
    $this->withToken('testing-service-token')->postJson('/api/v1/internal/wiki/dispatch', $body)->assertForbidden()->assertJsonPath('error.code', 'invalid_retrieval_actor');
});

it('runs a dispatch from validated data without an HTTP request and preserves actor proof checks', function (): void {
    auth()->logout();
    $operation = WikiFixtures::operation($this->workspace);
    $actor = WikiFixtures::actor($operation);
    $data = collect(['project_id' => $actor->projectId, 'api_key_id' => $actor->apiKeyId, 'workspace_id' => $actor->workspaceId, 'actor' => $actor->proof, 'action' => 'list_categories']);

    expect(DispatchWikiAction::run($data))->toHaveKey('categories', []);
    $operation->update(['lease_expires_at' => now()->subMinute()]);
    expect(fn () => DispatchWikiAction::run($data))->toThrow(WikiException::class, 'lease lost');
});

it('rejects missing wrong and public service tokens plus forged persisted provenance', function (): void {
    $operation = WikiFixtures::operation($this->workspace);
    $actor = WikiFixtures::actor($operation);
    $url = '/api/v1/internal/wiki/dispatch';
    $valid = ['project_id' => $actor->projectId, 'api_key_id' => $actor->apiKeyId, 'workspace_id' => $actor->workspaceId, 'actor' => $actor->proof, 'action' => 'list_categories', 'arguments' => []];

    $this->flushHeaders();
    $this->postJson($url, $valid)->assertForbidden();
    $this->withToken('wrong-service-token')->postJson($url, $valid)->assertForbidden();
    $this->withToken(WikiFixtures::tenant()['token'])->postJson($url, $valid)->assertForbidden();
    $this->withToken('testing-service-token')->postJson($url, $valid)->assertSuccessful();

    $foreign = WikiFixtures::tenant();
    $this->withToken('testing-service-token')->postJson($url, [...$valid, 'project_id' => $foreign['project']->id])->assertConflict()->assertJsonPath('error.code', 'lease_lost');
    $this->withToken('testing-service-token')->postJson($url, [...$valid, 'api_key_id' => WikiFixtures::secondKey($this->workspace)[0]->id])->assertConflict()->assertJsonPath('error.code', 'lease_lost');
    $this->withToken('testing-service-token')->postJson($url, array_diff_key($valid, ['project_id' => true]))->assertUnprocessable();
});

it('accepts the exact Go actor envelope without a user owner field', function (): void {
    $operation = WikiFixtures::operation($this->workspace);
    $actor = WikiFixtures::actor($operation);
    $data = collect(['project_id' => $actor->projectId, 'api_key_id' => $actor->apiKeyId, 'workspace_id' => $actor->workspaceId, 'actor' => $actor->proof, 'action' => 'list_categories', 'arguments' => []]);

    $this->flushHeaders();
    expect(DispatchWikiAction::run($data))->toHaveKey('categories', []);
});
