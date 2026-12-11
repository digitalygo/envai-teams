<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\Completion;
use App\Models\Project;
use App\Models\Workspace;

describe('Get Completion endpoint', function (): void {
    it('returns the completion metadata for the owner', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
        ]);
        $completion = Completion::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'chat_id' => $chat->getKey(),
            'project_id' => $project->getKey(),
            'status' => 'running',
            'finish_reason' => null,
            'model_orchestrator' => 'anthropic/claude-sonnet-4',
            'models_subagents' => ['openai/gpt-4o'],
            'usage' => [
                'prompt_tokens' => 120,
                'completion_tokens' => 80,
                'sprite_cpu_ms' => 1000,
                'sprite_ram_gb_ms' => 10,
            ],
            'cost_usd' => 0.000023,
            'content_hash' => 'abc123',
        ]);

        $response = $this->withToken($token)
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}/completions/{$completion->getKey()}");

        $response
            ->assertOk()
            ->assertJsonPath('data.id', $completion->getKey())
            ->assertJsonPath('data.workspace_id', $workspace->getKey())
            ->assertJsonPath('data.chat_id', $chat->getKey())
            ->assertJsonPath('data.project_id', $project->getKey())
            ->assertJsonPath('data.model_orchestrator', 'anthropic/claude-sonnet-4')
            ->assertJsonPath('data.models_subagents', ['openai/gpt-4o'])
            ->assertJsonPath('data.duration_ms', $completion->duration_ms)
            ->assertJsonPath('data.usage.prompt_tokens', 120)
            ->assertJsonPath('data.usage.completion_tokens', 80)
            ->assertJsonPath('data.usage.sprite_cpu_ms', 1000)
            ->assertJsonPath('data.usage.sprite_ram_gb_ms', 10)
            ->assertJsonPath('data.cost_usd', 0.000023)
            ->assertJsonPath('data.status', 'running')
            ->assertJsonPath('data.finish_reason', null)
            ->assertJsonPath('data.content_hash', 'abc123');
    });

    it('returns 404 for a completion of another project', function (): void {
        $owner = Project::factory()->create();
        $intruder = Project::factory()->create();
        $intruderToken = projectToken($intruder);
        $workspace = Workspace::factory()->create(['project_id' => $owner->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $owner->getKey(),
        ]);
        $completion = Completion::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'chat_id' => $chat->getKey(),
            'project_id' => $owner->getKey(),
        ]);

        $response = $this->withToken($intruderToken)
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}/completions/{$completion->getKey()}");

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns 404 for a non-existent completion', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
        ]);

        $response = $this->withToken($token)
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}/completions/cmpl_doesnotexist");

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns 404 when the completion belongs to another chat', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
        ]);
        $otherChat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
        ]);
        $completion = Completion::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'chat_id' => $otherChat->getKey(),
            'project_id' => $project->getKey(),
        ]);

        $response = $this->withToken($token)
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}/completions/{$completion->getKey()}");

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('never exposes content-like fields in the payload', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
        ]);
        $completion = Completion::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'chat_id' => $chat->getKey(),
            'project_id' => $project->getKey(),
        ]);

        $response = $this->withToken($token)
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}/completions/{$completion->getKey()}");

        $keys = function (array $value) use (&$keys): array {
            $found = array_keys($value);

            foreach ($value as $item) {
                if (is_array($item)) {
                    $found = array_merge($found, $keys($item));
                }
            }

            return $found;
        };

        expect($keys($response->json()))
            ->not->toContain('content')
            ->not->toContain('messages')
            ->not->toContain('delta')
            ->not->toContain('tool_output');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
        ]);
        $completion = Completion::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'chat_id' => $chat->getKey(),
            'project_id' => $project->getKey(),
        ]);

        $response = $this->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}/completions/{$completion->getKey()}");

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
