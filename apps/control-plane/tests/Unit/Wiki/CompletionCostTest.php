<?php

declare(strict_types=1);

use App\Http\Resources\v1\Completion\CompletionResource;
use App\Models\AiUsageScope;
use App\Models\Completion;
use App\Models\Project;
use App\Models\Team;
use App\Services\Wiki\UsageRecorder;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\DB;

it('exposes latest scoped provider costs without altering historical terminal metadata', function (): void {
    $completion = Completion::factory()->create(['cost_usd' => 0.5]);
    AiUsageScope::query()->create(['project_id' => $completion->project_id, 'api_key_id' => $completion->api_key_id, 'actor_user_id' => null, 'workspace_id' => $completion->workspace_id, 'chat_id' => $completion->chat_id, 'origin_type' => 'turn', 'origin_id' => $completion->id]);
    $usage = app(UsageRecorder::class);
    $invocation = $usage->prepare(['logical_request_id' => 'turn', 'project_id' => $completion->project_id, 'api_key_id' => $completion->api_key_id, 'workspace_id' => $completion->workspace_id, 'origin_type' => 'turn', 'origin_id' => $completion->id, 'chat_id' => $completion->chat_id, 'purpose' => 'orchestrator', 'provider' => 'openrouter', 'provider_account' => 'default', 'requested_model' => 'model']);
    $pending = (new CompletionResource($completion))->toArray(Request::create('/', 'GET', server: ['HTTP_X_ENVAI_CONTRACT_VERSION' => '3']));
    expect($pending['cost_usd'])->toBeNull()->and($pending['usage_cost']['status'])->toBe('pending')->and($pending['billing'])->toBe(['status' => 'inactive']);
    $usage->mark($invocation->id, 'completed');
    $usage->observe($invocation->id, 'reported', ['provenance' => 'provider_reported', 'currency' => 'USD', 'amount' => '0.75']);
    $usage->closeScope('turn', $completion->id);
    $known = (new CompletionResource($completion))->toArray(Request::create('/', 'GET', server: ['HTTP_X_ENVAI_CONTRACT_VERSION' => '3']));
    expect($known['usage_cost']['status'])->toBe('complete')->and($known['cost_usd'])->toBe(0.75);
    $completion->update(['cost_usd' => null]);
    expect((new CompletionResource($completion))->toArray(Request::create('/', 'GET', server: ['HTTP_X_ENVAI_CONTRACT_VERSION' => '3']))['cost_usd'])->toBe(0.75);
});

it('retains historical legacy aggregate and omits an unavailable per-call projection', function (): void {
    $completion = Completion::factory()->create(['cost_usd' => 0.25]);
    $data = (new CompletionResource($completion))->toArray(Request::create('/', 'GET', server: ['HTTP_X_ENVAI_CONTRACT_VERSION' => '3']));
    expect($data['cost_usd'])->toBe(0.25)->and($data)->not->toHaveKey('usage_cost');
    $this->withToken(projectToken(Project::query()->findOrFail($completion->project_id)))->getJson('/api/v1/workspaces/'.$completion->workspace_id.'/chats/'.$completion->chat_id.'/completions/'.$completion->id)->assertSuccessful()->assertJsonMissingPath('data.usage_cost')->assertJsonPath('data.cost_usd', 0.25);
});

it('keeps the immutable failed terminal snapshot while late GET cost evidence reconciles', function (): void {
    $completion = Completion::factory()->create(['status' => 'failed', 'cost_usd' => null]);
    AiUsageScope::query()->create(['project_id' => $completion->project_id, 'api_key_id' => $completion->api_key_id, 'actor_user_id' => null, 'workspace_id' => $completion->workspace_id, 'chat_id' => $completion->chat_id, 'origin_type' => 'turn', 'origin_id' => $completion->id]);
    $usage = app(UsageRecorder::class);
    $invocation = $usage->prepare(['logical_request_id' => 'late-turn', 'project_id' => $completion->project_id, 'api_key_id' => $completion->api_key_id, 'workspace_id' => $completion->workspace_id, 'origin_type' => 'turn', 'origin_id' => $completion->id, 'chat_id' => $completion->chat_id, 'purpose' => 'orchestrator', 'provider' => 'openrouter', 'provider_account' => 'default', 'requested_model' => 'model']);
    $usage->mark($invocation->id, 'outcome_unknown');
    $usage->closeScope('turn', $completion->id);
    $snapshot = ['event_id' => 'evt-terminal', 'occurred_at' => now()->toISOString(), 'data' => ['status' => 'failed', 'usage_cost' => $usage->project('turn', $completion->id)]];
    DB::table('execution_turn_journal')->insert(['turn_id' => $completion->id, 'project_id' => $completion->project_id, 'api_key_id' => $completion->api_key_id, 'actor_user_id' => null, 'workspace_id' => $completion->workspace_id, 'chat_id' => $completion->chat_id, 'team_id' => $completion->team_id, 'status' => 'failed', 'started_at' => $completion->started_at, 'finished_at' => $completion->finished_at, 'terminal_event_type' => 'turn.failed', 'terminal_payload' => json_encode($snapshot, JSON_THROW_ON_ERROR), 'created_at' => now(), 'updated_at' => now()]);
    $endpoint = '/api/v1/workspaces/'.$completion->workspace_id.'/chats/'.$completion->chat_id.'/completions/'.$completion->id;
    $this->withToken(projectToken(Project::query()->findOrFail($completion->project_id)))->withHeaders(['X-Envai-Contract-Version' => '3']);
    $before = $this->getJson($endpoint)->assertSuccessful()->assertJsonPath('data.cost_usd', null)->assertJsonPath('data.terminal_snapshot.event_type', 'turn.failed')->json('data');
    $usage->observe($invocation->id, 'late-reported', ['provenance' => 'provider_reported', 'currency' => 'USD', 'amount' => '1.25']);
    $after = $this->getJson($endpoint)->assertSuccessful()->assertJsonPath('data.cost_usd', 1.25)->assertJsonPath('data.usage_cost.status', 'complete')->json('data');
    expect($after['terminal_snapshot'])->toBe($before['terminal_snapshot'])->and($after['finished_at'])->toBe($before['finished_at'])->and($completion->fresh()->cost_usd)->toBeNull();
    $otherTeam = Team::factory()->create(['project_id' => $completion->project_id]);
    DB::table('execution_turn_journal')->where('turn_id', $completion->id)->update(['team_id' => $otherTeam->id]);
    $this->getJson($endpoint)->assertSuccessful()->assertJsonPath('data.terminal_snapshot', null);
});

it('keeps detached completion accounting without exposing task terminal snapshots in the turn contract', function (): void {
    $completion = Completion::factory()->create(['cost_usd' => 0.5, 'status' => 'failed']);
    $snapshot = ['status' => 'failed', 'error' => 'task failed'];
    DB::table('execution_turn_journal')->insert(['execution_kind' => 'task', 'turn_id' => $completion->id, 'project_id' => $completion->project_id, 'api_key_id' => $completion->api_key_id, 'actor_user_id' => null, 'workspace_id' => $completion->workspace_id, 'chat_id' => $completion->chat_id, 'team_id' => $completion->team_id, 'status' => 'failed', 'started_at' => $completion->started_at, 'finished_at' => $completion->finished_at, 'terminal_event_type' => 'task.failed', 'terminal_payload' => json_encode($snapshot, JSON_THROW_ON_ERROR), 'created_at' => now(), 'updated_at' => now()]);
    $endpoint = '/api/v1/workspaces/'.$completion->workspace_id.'/chats/'.$completion->chat_id.'/completions/'.$completion->id;
    $this->withToken(projectToken(Project::query()->findOrFail($completion->project_id)))->withHeaders(['X-Envai-Contract-Version' => '3']);
    $this->getJson($endpoint)->assertSuccessful()->assertJsonPath('data.cost_usd', 0.5)->assertJsonPath('data.status', 'failed')->assertJsonPath('data.terminal_snapshot', null);
});
