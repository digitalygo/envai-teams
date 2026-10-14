<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\User;
use App\Models\Workspace;

describe('Get Chat Cron endpoint', function (): void {
    it('returns a cron of the workspace owned by the authenticated user', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'user_id' => $user->getKey()]);
        $cron = ChatCron::factory()->forChat($chat)->create([
            'prompt' => 'Nightly digest',
            'status' => 'active',
            'scheduled_count' => 3,
            'delivery_count' => 2,
        ]);

        $response = $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}");

        $response
            ->assertOk()
            ->assertJsonPath('data.id', $cron->getKey())
            ->assertJsonPath('data.origin_chat_id', $chat->getKey())
            ->assertJsonPath('data.prompt', 'Nightly digest')
            ->assertJsonPath('data.scheduled_count', 3)
            ->assertJsonPath('data.delivery_count', 2)
            ->assertJsonPath('data.status', 'active')
            ->assertJsonMissingPath('data.user_id');
    });

    it('returns 404 for a foreign cron without leaking it', function (): void {
        $owner = User::factory()->create();
        $intruder = User::factory()->create();
        $ownerWorkspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);
        $ownerChat = Chat::factory()->create(['workspace_id' => $ownerWorkspace->getKey(), 'user_id' => $owner->getKey()]);
        $cron = ChatCron::factory()->forChat($ownerChat)->create();

        $intruderWorkspace = Workspace::factory()->create(['user_id' => $intruder->getKey()]);

        $this->actingAs($intruder)
            ->getJson("/api/v1/workspaces/{$ownerWorkspace->getKey()}/crons/{$cron->getKey()}")
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found');

        $this->actingAs($intruder)
            ->getJson("/api/v1/workspaces/{$intruderWorkspace->getKey()}/crons/{$cron->getKey()}")
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');

        expect(ChatCron::query()->find($cron->getKey()))->not->toBeNull();
    });

    it('returns 404 for a cancelled cron and for a cron of another workspace', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'user_id' => $user->getKey()]);
        $cancelled = ChatCron::factory()->forChat($chat)->cancelled()->create();

        $otherWorkspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $otherChat = Chat::factory()->create(['workspace_id' => $otherWorkspace->getKey(), 'user_id' => $user->getKey()]);
        $other = ChatCron::factory()->forChat($otherChat)->create();

        $this->actingAs($user)
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}/crons/{$cancelled->getKey()}")
            ->assertNotFound();

        $this->actingAs($user)
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}/crons/{$other->getKey()}")
            ->assertNotFound();
    });

    it('returns 404 for a non-existent cron', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $this->actingAs($user)
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}/crons/cron_01j5abcdefghjkmnpqrstvwxyz")
            ->assertNotFound();
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'user_id' => $user->getKey()]);
        $cron = ChatCron::factory()->forChat($chat)->create();

        $this->getJson("/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}")
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
