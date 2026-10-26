<?php

declare(strict_types=1);

use App\Models\AiInvocation;
use App\Models\AiUsageScope;
use App\Models\Completion;
use App\Models\Project;
use App\Models\Workspace;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

function metadataCompletion(Project $project, array $attributes = []): Completion
{
    $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);

    return Completion::factory()->create([
        'workspace_id' => $workspace->getKey(),
        ...$attributes,
    ]);
}

function completionScope(Completion $completion): AiUsageScope
{
    return AiUsageScope::query()->create([
        'project_id' => $completion->project_id,
        'api_key_id' => $completion->api_key_id,
        'workspace_id' => $completion->workspace_id,
        'chat_id' => $completion->chat_id,
        'origin_type' => 'turn',
        'origin_id' => $completion->getKey(),
        'status' => 'closed',
        'close_requested_at' => now(),
    ]);
}

function completionInvocation(Completion $completion, string $status = 'completed'): AiInvocation
{
    $invocation = new AiInvocation([
        'attempt_id' => 'att_'.(string) Str::ulid(),
        'logical_request_id' => 'req_'.(string) Str::ulid(),
        'project_id' => $completion->project_id,
        'api_key_id' => $completion->api_key_id,
        'workspace_id' => $completion->workspace_id,
        'origin_type' => 'turn',
        'origin_id' => $completion->getKey(),
        'purpose' => 'orchestrator',
        'provider' => 'openrouter',
        'provider_account' => 'default',
        'requested_model' => 'model',
        'status' => $status,
        'usage' => [],
        'metadata' => [],
        'started_at' => now(),
    ]);
    $invocation->setUniqueIds();
    $invocation->save();

    return $invocation;
}

describe('completion metadata boundary', function (): void {
    it('rejects a scoped completion whose usage scope belongs to another project', function (): void {
        $project = Project::factory()->create();
        $completion = metadataCompletion($project);
        $otherProject = Project::factory()->create();
        $foreignCompletion = metadataCompletion($otherProject);

        AiUsageScope::query()->create([
            'project_id' => $foreignCompletion->project_id,
            'api_key_id' => $foreignCompletion->api_key_id,
            'workspace_id' => $foreignCompletion->workspace_id,
            'chat_id' => $foreignCompletion->chat_id,
            'origin_type' => 'turn',
            'origin_id' => $completion->getKey(),
            'status' => 'closed',
        ]);

        $this->withToken(projectToken($project))
            ->getJson('/api/v1/workspaces/'.$completion->workspace_id.'/chats/'.$completion->chat_id.'/completions/'.$completion->getKey())
            ->assertForbidden();
    });

    it('projects a closed empty scope as a zero cost', function (): void {
        $project = Project::factory()->create();
        $completion = metadataCompletion($project, ['cost_usd' => null]);
        completionScope($completion);

        $this->withToken(projectToken($project))
            ->getJson('/api/v1/workspaces/'.$completion->workspace_id.'/chats/'.$completion->chat_id.'/completions/'.$completion->getKey())
            ->assertOk()
            ->assertJsonPath('data.cost_usd', 0);
    });

    it('projects a single usd priced observation as the completion cost', function (): void {
        $project = Project::factory()->create();
        $completion = metadataCompletion($project, ['cost_usd' => null]);
        completionScope($completion);
        $invocation = completionInvocation($completion);

        DB::table('usage_cost_observations')->insert([
            'id' => 'uco_'.(string) Str::ulid(),
            'invocation_id' => $invocation->getKey(),
            'observation_key' => 'reported',
            'payload_hash' => hash('sha256', 'reported'),
            'provenance' => 'provider_reported',
            'currency' => 'USD',
            'amount' => '1.250000000000',
            'units' => '{}',
            'formula' => '{}',
            'observed_at' => now(),
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        $this->withToken(projectToken($project))
            ->getJson('/api/v1/workspaces/'.$completion->workspace_id.'/chats/'.$completion->chat_id.'/completions/'.$completion->getKey())
            ->assertOk()
            ->assertJsonPath('data.cost_usd', 1.25);
    });

    it('exposes the terminal snapshot of a finished turn', function (): void {
        $project = Project::factory()->create();
        $completion = metadataCompletion($project);

        DB::table('execution_turn_journal')->insert([
            'turn_id' => $completion->getKey(),
            'chat_id' => $completion->chat_id,
            'project_id' => $completion->project_id,
            'api_key_id' => $completion->api_key_id,
            'workspace_id' => $completion->workspace_id,
            'team_id' => $completion->team_id,
            'claim_token' => 'claim',
            'fence' => 1,
            'status' => 'completed',
            'started_at' => now(),
            'finished_at' => now(),
            'terminal_event_type' => 'turn.completed',
            'terminal_payload' => json_encode(['ok' => true], JSON_THROW_ON_ERROR),
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        $this->withToken(projectToken($project))
            ->withHeader('X-Envai-Contract-Version', '3')
            ->getJson('/api/v1/workspaces/'.$completion->workspace_id.'/chats/'.$completion->chat_id.'/completions/'.$completion->getKey())
            ->assertOk()
            ->assertJsonPath('data.terminal_snapshot.ok', true)
            ->assertJsonPath('data.terminal_snapshot.event_type', 'turn.completed');
    });
});
