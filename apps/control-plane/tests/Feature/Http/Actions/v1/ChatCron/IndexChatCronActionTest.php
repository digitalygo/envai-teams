<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\User;

function indexCronWorkspaceCron(User $user, string $status = 'active'): ChatCron
{
    $workspace = cronWorkspaceFor($user);
    $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);

    return ChatCron::factory()->forChat($chat)->create(['status' => $status]);
}

describe('Index Chat Cron endpoint', function (): void {
    it('lists only the crons of the requested workspace excluding cancelled ones', function (): void {
        $user = User::factory()->create();
        $workspace = cronWorkspaceFor($user);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);
        $cron = ChatCron::factory()->forChat($chat)->create([
            'prompt' => 'Morning report',
            'status' => 'active',
        ]);
        ChatCron::factory()->forChat($chat)->cancelled()->create();

        $otherWorkspace = cronWorkspaceFor($user);
        $otherChat = Chat::factory()->create(['workspace_id' => $otherWorkspace->getKey(), 'project_id' => $otherWorkspace->project_id]);
        ChatCron::factory()->forChat($otherChat)->create();

        $foreignUser = User::factory()->create();
        $foreignWorkspace = cronWorkspaceFor($foreignUser);
        $foreignChat = Chat::factory()->create(['workspace_id' => $foreignWorkspace->getKey(), 'project_id' => $foreignWorkspace->project_id]);
        ChatCron::factory()->forChat($foreignChat)->create();

        $response = $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/crons");

        $response
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $cron->getKey())
            ->assertJsonPath('data.0.workspace_id', $workspace->getKey())
            ->assertJsonPath('data.0.origin_chat_id', $chat->getKey())
            ->assertJsonPath('data.0.team_id', $chat->team_id)
            ->assertJsonPath('data.0.target_mode', 'same_chat')
            ->assertJsonPath('data.0.prompt', 'Morning report')
            ->assertJsonPath('data.0.interval_minutes', 60)
            ->assertJsonPath('data.0.daily_at', null)
            ->assertJsonPath('data.0.timezone', null)
            ->assertJsonPath('data.0.status', 'active')
            ->assertJsonPath('data.0.scheduled_count', 0)
            ->assertJsonPath('data.0.delivery_count', 0)
            ->assertJsonMissingPath('data.0.user_id')
            ->assertJsonStructure([
                'data' => [[
                    'id',
                    'workspace_id',
                    'origin_chat_id',
                    'team_id',
                    'target_mode',
                    'prompt',
                    'interval_minutes',
                    'daily_at',
                    'timezone',
                    'start_at',
                    'repeat_count',
                    'until',
                    'status',
                    'scheduled_count',
                    'delivery_count',
                    'next_due_at',
                    'max_until',
                    'created_at',
                    'updated_at',
                ]],
            ]);
    });

    it('filters by origin chat and status and orders by created_at then id', function (): void {
        $user = User::factory()->create();
        $workspace = cronWorkspaceFor($user);
        $firstChat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);
        $secondChat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);

        $first = ChatCron::factory()->forChat($firstChat)->create([
            'status' => 'completed',
            'created_at' => '2026-01-01 00:00:00',
        ]);
        $second = ChatCron::factory()->forChat($firstChat)->create([
            'status' => 'completed',
            'created_at' => '2026-01-02 00:00:00',
        ]);
        $active = ChatCron::factory()->forChat($secondChat)->create(['status' => 'active']);

        $response = $this->actingAs($user)
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}/crons?origin_chat_id={$firstChat->getKey()}&status=completed");

        $response
            ->assertOk()
            ->assertJsonCount(2, 'data')
            ->assertJsonPath('data.0.id', $first->getKey())
            ->assertJsonPath('data.1.id', $second->getKey());

        $this->actingAs($user)
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}/crons?status=active")
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $active->getKey());
    });

    it('rejects a cancelled status filter and a foreign workspace', function (): void {
        $user = User::factory()->create();
        $workspace = cronWorkspaceFor($user);
        $foreign = cronWorkspaceFor(User::factory()->create());

        $this->actingAs($user)
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}/crons?status=cancelled")
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        $this->actingAs($user)
            ->getJson("/api/v1/workspaces/{$foreign->getKey()}/crons")
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $user = User::factory()->create();
        $cron = indexCronWorkspaceCron($user);

        $this->getJson("/api/v1/workspaces/{$cron->workspace_id}/crons")
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
