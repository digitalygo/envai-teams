<?php

declare(strict_types=1);

use App\Actions\v1\Wiki\DispatchWikiAction;
use App\Models\Chat;
use App\Models\WikiCategory;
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
    $assignment->update(['classification_status' => 'new_category']);
    $call('create_category_with_raw', ['file_id' => $source->id, 'name' => 'Early', 'description' => 'Early category', 'entry_description' => 'Early source'])->assertConflict()->assertJsonPath('error.code', 'summary_not_started');
    $summary = $call('begin_source_summary', ['file_id' => $source->id, 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version'), 'invocable' => true])->assertSuccessful()->assertJsonPath('data.invoke', true)->json('data');
    $description = " \t".str_repeat('分類語', 8001)."\n\n".str_repeat('é', 8001)." \n";
    $completed = $call('complete_source_summary', ['file_id' => $source->id, 'owner_nonce' => $summary['owner_nonce'], 'source_checksum' => $summary['source_checksum'], 'invocation_id' => 'ainv_fixture', 'description' => $description, 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version')])->assertSuccessful()->assertJsonPath('data.status', 'ready')->json('data');
    $checkpoint = $assignment->fresh()->source_summary;
    expect($completed['description'])->toBe($description)
        ->and($checkpoint['description'])->toBe($description)
        ->and($checkpoint['description_sha256'])->toBe(hash('sha256', $description));
    $createdResponse = $call('create_category_with_raw', ['file_id' => $source->id, 'name' => ' Topic ', 'description' => " \tTopic description\n", 'entry_description' => $description])->assertSuccessful()->assertJsonPath('data.entry_type', 'raw')->assertJsonPath('data.file_id', $source->id);
    $created = $createdResponse->json('data');
    $createdCategory = WikiCategory::query()->findOrFail($created['category_id']);
    expect($created['description'])->toBe($description)
        ->and($createdCategory->name)->toBe('Topic')
        ->and($createdCategory->description)->toBe('Topic description');
    $call('upsert_raw_reference', ['file_id' => $source->id, 'category_id' => $created['category_id'], 'description' => 'Authoritative source'])->assertConflict()->assertJsonPath('error.code', 'classification_category_mismatch');
    $call('confirm_inbox_file', ['path' => $assignment->assigned_path])->assertSuccessful()->assertJsonPath('data.status', 'succeeded');
    $index = $call('get_category_index', ['category_id' => $created['category_id'], 'all' => true])->assertSuccessful()->assertJsonPath('data.total_count', 1)->json('data');
    expect($index['entries'][0]['description'])->toBe($description);
    $call('finish_operation', ['status' => 'completed', 'phases' => ['inbox' => ['status' => 'completed']]])->assertSuccessful()->assertJsonPath('data.status', 'completed');
    $call('finish_operation', ['status' => 'completed', 'phases' => ['inbox' => ['status' => 'completed']]])->assertSuccessful();
});

it('enforces assigned category for code-only raw upserts and returns the persisted reference', function (): void {
    $filesystem = new MemoryManagedFilesystem;
    app()->instance(ManagedFilesystem::class, $filesystem);
    $source = WikiFixtures::source($this->workspace);
    $operation = WikiFixtures::operation($this->workspace);
    $assignment = WikiFixtures::assign($operation, $source);
    $actor = WikiFixtures::actor($operation);
    $call = fn (string $action, array $arguments = []) => $this->withToken('testing-service-token')->postJson('/api/v1/internal/wiki/dispatch', ['project_id' => $actor->projectId, 'api_key_id' => $actor->apiKeyId, 'workspace_id' => $actor->workspaceId, 'actor' => $actor->proof, 'action' => $action, 'arguments' => $arguments]);
    $assignment->update(['classification_status' => 'assigned', 'category_id' => 'cat_other']);
    $call('create_category_with_raw', ['file_id' => $source->id, 'name' => 'Early', 'description' => 'Early category', 'entry_description' => 'Early source'])->assertConflict()->assertJsonPath('error.code', 'classification_category_mismatch');
    $category = app(CatalogService::class)->createWithRaw($this->workspace->id, $source->id, 'Topic', 'Topic details', 'First source');
    $summary = $call('begin_source_summary', ['file_id' => $source->id, 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version'), 'invocable' => true])->assertSuccessful()->json('data');
    $description = " \t".str_repeat('語', 12001)."\n\n".str_repeat('é', 12001)." \n";
    $call('complete_source_summary', ['file_id' => $source->id, 'owner_nonce' => $summary['owner_nonce'], 'source_checksum' => $summary['source_checksum'], 'invocation_id' => 'ainv_fixture', 'description' => $description, 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version')])->assertSuccessful();
    $assignment->update(['classification_status' => 'pending', 'category_id' => null]);
    $call('upsert_raw_reference', ['file_id' => $source->id, 'category_id' => $category['category_id'], 'description' => 'Authoritative source'])->assertConflict()->assertJsonPath('error.code', 'classification_category_mismatch');
    $assignment->update(['classification_status' => 'new_category']);
    $call('upsert_raw_reference', ['file_id' => $source->id, 'category_id' => $category['category_id'], 'description' => 'Authoritative source'])->assertConflict()->assertJsonPath('error.code', 'classification_category_mismatch');
    $assignment->update(['classification_status' => 'submitting']);
    $call('upsert_raw_reference', ['file_id' => $source->id, 'category_id' => $category['category_id'], 'description' => 'Authoritative source'])->assertConflict()->assertJsonPath('error.code', 'classification_category_mismatch');
    $assignment->update(['classification_status' => 'assigned', 'category_id' => 'cat_other']);
    $call('upsert_raw_reference', ['file_id' => $source->id, 'category_id' => $category['category_id'], 'description' => 'Authoritative source'])->assertConflict()->assertJsonPath('error.code', 'classification_category_mismatch');
    $assignment->update(['classification_status' => 'assigned', 'category_id' => $category['category_id']]);
    $call('upsert_raw_reference', ['file_id' => $source->id, 'category_id' => $category['category_id'], 'description' => 'Subagent rewrite'])->assertUnprocessable()->assertJsonPath('error.code', 'summary_description_mismatch');
    $upserted = $call('upsert_raw_reference', ['file_id' => $source->id, 'category_id' => $category['category_id'], 'description' => $description])->assertSuccessful()->assertJsonPath('data.entry_type', 'raw')->assertJsonPath('data.file_id', $source->id)->json('data');
    expect($upserted['description'])->toBe($description);
});

it('validates and replays summary failure transitions with withdrawal precedence', function (): void {
    $filesystem = new MemoryManagedFilesystem;
    app()->instance(ManagedFilesystem::class, $filesystem);
    $source = WikiFixtures::source($this->workspace);
    $operation = WikiFixtures::operation($this->workspace);
    WikiFixtures::assign($operation, $source);
    $actor = WikiFixtures::actor($operation);
    $call = fn (string $action, array $arguments = []) => $this->withToken('testing-service-token')->postJson('/api/v1/internal/wiki/dispatch', ['project_id' => $actor->projectId, 'api_key_id' => $actor->apiKeyId, 'workspace_id' => $actor->workspaceId, 'actor' => $actor->proof, 'action' => $action, 'arguments' => $arguments]);
    $summary = $call('begin_source_summary', ['file_id' => $source->id, 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version'), 'invocable' => true])->assertSuccessful()->json('data');
    $failure = ['file_id' => $source->id, 'owner_nonce' => $summary['owner_nonce'], 'source_checksum' => $summary['source_checksum'], 'status' => 'outcome_unknown', 'invocation_id' => 'ainv_a', 'error_code' => 'provider_outcome_unknown', 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version')];
    $call('fail_source_summary', [...$failure, 'status' => 'submitted'])->assertUnprocessable();
    $call('fail_source_summary', ['file_id' => $source->id, 'status' => 'failed'])->assertUnprocessable();
    $call('complete_source_summary', ['file_id' => $source->id, 'owner_nonce' => $summary['owner_nonce'], 'source_checksum' => $summary['source_checksum'], 'description' => 'Description', 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version')])->assertUnprocessable();
    $call('fail_source_summary', $failure)->assertSuccessful()->assertJsonPath('data.status', 'outcome_unknown');
    $call('fail_source_summary', $failure)->assertSuccessful()->assertJsonPath('data.status', 'outcome_unknown');
    $call('fail_source_summary', [...$failure, 'invocation_id' => 'ainv_b'])->assertConflict()->assertJsonPath('error.code', 'summary_state_conflict');

    $readySource = WikiFixtures::source($this->workspace);
    WikiFixtures::assign($operation, $readySource, 2);
    $readySummary = $call('begin_source_summary', ['file_id' => $readySource->id, 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version'), 'invocable' => true])->assertSuccessful()->json('data');
    $call('complete_source_summary', ['file_id' => $readySource->id, 'owner_nonce' => $readySummary['owner_nonce'], 'source_checksum' => $readySummary['source_checksum'], 'invocation_id' => 'ainv_ready', 'description' => 'Ready description', 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version')])->assertSuccessful();
    $call('fail_source_summary', ['file_id' => $readySource->id, 'owner_nonce' => $readySummary['owner_nonce'], 'source_checksum' => $readySummary['source_checksum'], 'status' => 'failed', 'error_code' => 'summary_failed', 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version')])->assertSuccessful()->assertJsonPath('data.status', 'ready');

    $withdrawnSource = WikiFixtures::source($this->workspace);
    WikiFixtures::assign($operation, $withdrawnSource, 3);
    $withdrawnSummary = $call('begin_source_summary', ['file_id' => $withdrawnSource->id, 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version'), 'invocable' => true])->assertSuccessful()->json('data');
    app(SourceStagingService::class)->withdraw($this->workspace->id, $withdrawnSource->id);
    $call('fail_source_summary', ['file_id' => $withdrawnSource->id, 'owner_nonce' => $withdrawnSummary['owner_nonce'], 'source_checksum' => $withdrawnSummary['source_checksum'], 'status' => 'failed', 'error_code' => 'summary_failed', 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version')])->assertConflict()->assertJsonPath('error.code', 'source_withdrawn');
});

it('rejects unapproved summary models and does not create an intent without an available summarizer', function (): void {
    $source = WikiFixtures::source($this->workspace);
    $operation = WikiFixtures::operation($this->workspace);
    WikiFixtures::assign($operation, $source);
    $actor = WikiFixtures::actor($operation);
    $call = fn (string $action, array $arguments = []) => $this->withToken('testing-service-token')->postJson('/api/v1/internal/wiki/dispatch', ['project_id' => $actor->projectId, 'api_key_id' => $actor->apiKeyId, 'workspace_id' => $actor->workspaceId, 'actor' => $actor->proof, 'action' => $action, 'arguments' => $arguments]);
    $call('begin_source_summary', ['file_id' => $source->id, 'model' => 'scaledown/extract', 'prompt_version' => config('wiki.summary_prompt_version'), 'invocable' => true])->assertConflict()->assertJsonPath('error.code', 'summary_binding_mismatch');
    $call('begin_source_summary', ['file_id' => $source->id, 'model' => config('wiki.summary_model'), 'prompt_version' => 'wiki-summary-v1', 'invocable' => true])->assertConflict()->assertJsonPath('error.code', 'summary_binding_mismatch');
    $call('begin_source_summary', ['file_id' => $source->id, 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version'), 'invocable' => false])->assertConflict()->assertJsonPath('error.code', 'summary_provider_unavailable');
    $stored = DB::table('wiki_operation_files')->where('operation_id', $operation->id)->where('file_id', $source->id)->value('source_summary');
    expect($stored)->toBeNull();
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
    $publicKey = WikiFixtures::tenant()['token'];
    $this->withToken($publicKey)->postJson($url, $valid)->assertForbidden();
    config(['wiki.service_token' => $publicKey]);
    $this->withToken($publicKey)->postJson($url, $valid)->assertForbidden();
    config(['wiki.service_token' => 'testing-service-token']);
    $this->withToken('testing-service-token')->postJson($url, $valid)->assertSuccessful();

    $foreign = WikiFixtures::tenant();
    $this->withToken('testing-service-token')->postJson($url, [...$valid, 'project_id' => $foreign['project']->id])->assertConflict()->assertJsonPath('error.code', 'lease_lost');
    $this->withToken('testing-service-token')->postJson($url, [...$valid, 'api_key_id' => WikiFixtures::secondKey($this->workspace)[0]->id])->assertConflict()->assertJsonPath('error.code', 'lease_lost');
    $this->withToken('testing-service-token')->postJson($url, array_diff_key($valid, ['project_id' => true]))->assertUnprocessable();
    $this->withToken('testing-service-token')->postJson($url, [...$valid, 'user_id' => 'usr_legacy'])->assertUnprocessable();
});

it('accepts the exact Go actor envelope without a user owner field', function (): void {
    $operation = WikiFixtures::operation($this->workspace);
    $actor = WikiFixtures::actor($operation);
    $data = collect(['project_id' => $actor->projectId, 'api_key_id' => $actor->apiKeyId, 'workspace_id' => $actor->workspaceId, 'actor' => $actor->proof, 'action' => 'list_categories', 'arguments' => []]);

    $this->flushHeaders();
    expect(DispatchWikiAction::run($data))->toHaveKey('categories', []);
});

it('admits only the authorized ZDR fallback model and keeps its exact plain summary binding', function (): void {
    $source = WikiFixtures::source($this->workspace);
    $operation = WikiFixtures::operation($this->workspace);
    WikiFixtures::assign($operation, $source);
    $actor = WikiFixtures::actor($operation);
    $call = fn (string $action, array $arguments = []) => $this->withToken('testing-service-token')->postJson('/api/v1/internal/wiki/dispatch', ['project_id' => $actor->projectId, 'api_key_id' => $actor->apiKeyId, 'workspace_id' => $actor->workspaceId, 'actor' => $actor->proof, 'action' => $action, 'arguments' => $arguments]);
    $arguments = ['file_id' => $source->id, 'model' => 'mistralai/mistral-5-flash', 'prompt_version' => 'wiki-summary-v2', 'invocable' => true];
    $call('begin_source_summary', [...$arguments, 'model' => 'mistralai/other-model'])->assertConflict();
    $summary = $call('begin_source_summary', $arguments)->assertSuccessful()->assertJsonPath('data.invoke', true)->assertJsonPath('data.model', $arguments['model'])->json('data');
    $description = "  First paragraph.\n\nSecond paragraph.  ";
    $complete = ['file_id' => $source->id, 'owner_nonce' => $summary['owner_nonce'], 'source_checksum' => $summary['source_checksum'], 'invocation_id' => 'ainv_fallback', 'description' => $description, 'model' => $arguments['model'], 'prompt_version' => $arguments['prompt_version']];
    $call('complete_source_summary', [...$complete, 'model' => 'scaledown/summarize'])->assertConflict();
    $call('complete_source_summary', $complete)->assertSuccessful()->assertJsonPath('data.status', 'ready')->assertJsonPath('data.description', $description);
    $call('begin_source_summary', [...$arguments, 'model' => 'scaledown/summarize'])->assertSuccessful()->assertJsonPath('data.invoke', false)->assertJsonPath('data.model', $arguments['model'])->assertJsonPath('data.description', $description);
});
