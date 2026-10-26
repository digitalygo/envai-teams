<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\User;
use Tests\Support\InteractsWithContentCleanup;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class, InteractsWithContentCleanup::class);

describe('Get Chat Cron endpoint', function (): void {
    it('returns a cron of a project the authenticated user can access', function (): void {
        $user = User::factory()->create();
        $workspace = cronWorkspaceFor($user);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);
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
        $ownerWorkspace = cronWorkspaceFor($owner);
        $ownerChat = Chat::factory()->create(['workspace_id' => $ownerWorkspace->getKey(), 'project_id' => $ownerWorkspace->project_id]);
        $cron = ChatCron::factory()->forChat($ownerChat)->create();

        $intruderWorkspace = cronWorkspaceFor($intruder);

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

    it('scopes assigned humans and project keys to one project within a shared company', function (): void {
        $company = $this->createCompany();
        $user = $this->companyUser($company);
        $project = $this->createProject($company);
        $unassignedProject = $this->createProject($company);
        $this->assignProject($project, $user);
        [$workspace, , $chat] = $this->conversation($project);
        [$unassignedWorkspace] = $this->conversation($unassignedProject);
        $cron = ChatCron::factory()->forChat($chat)->create();
        [, $token] = $this->projectKey($project);

        $this->actingAs($user)
            ->getJson('/api/v1/workspaces/'.$workspace->getKey().'/crons/'.$cron->getKey())
            ->assertOk();

        $this->actingAs($user)
            ->getJson('/api/v1/workspaces/'.$unassignedWorkspace->getKey().'/crons')
            ->assertNotFound();

        $this->withToken($token)
            ->getJson('/api/v1/workspaces/'.$unassignedWorkspace->getKey().'/crons')
            ->assertNotFound();

        $this->withToken($token)
            ->withHeader('X-Envai-Project-Id', $unassignedProject->getKey())
            ->getJson('/api/v1/workspaces/'.$workspace->getKey().'/crons')
            ->assertForbidden();
    });

    it('returns 404 for a cancelled cron and for a cron of another workspace', function (): void {
        $user = User::factory()->create();
        $workspace = cronWorkspaceFor($user);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);
        $cancelled = ChatCron::factory()->forChat($chat)->cancelled()->create();

        $otherWorkspace = cronWorkspaceFor($user);
        $otherChat = Chat::factory()->create(['workspace_id' => $otherWorkspace->getKey(), 'project_id' => $otherWorkspace->project_id]);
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
        $workspace = cronWorkspaceFor($user);

        $this->actingAs($user)
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}/crons/cron_01j5abcdefghjkmnpqrstvwxyz")
            ->assertNotFound();
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $user = User::factory()->create();
        $workspace = cronWorkspaceFor($user);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);
        $cron = ChatCron::factory()->forChat($chat)->create();

        $this->getJson("/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}")
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
