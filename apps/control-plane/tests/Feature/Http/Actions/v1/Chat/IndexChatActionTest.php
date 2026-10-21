<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\Project;
use App\Models\Team;
use App\Models\Workspace;

describe('Index Chat endpoint', function (): void {
    it('lists only the chats of the requested workspace', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $otherWorkspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
        ]);
        Chat::factory()->create([
            'workspace_id' => $otherWorkspace->getKey(),
            'project_id' => $project->getKey(),
        ]);

        $response = $this->withToken($token)->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats");

        $response
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $chat->getKey())
            ->assertJsonPath('data.0.workspace_id', $workspace->getKey())
            ->assertJsonPath('data.0.project_id', $project->getKey())
            ->assertJsonPath('data.0.title', null);
    });

    it('returns null and string titles for the listed chats', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'created_at' => '2026-01-01 00:00:00',
        ]);
        $titled = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'created_at' => '2026-01-02 00:00:00',
        ]);
        $titled->title = 'Sprint planning';
        $titled->save();

        $response = $this->withToken($token)->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats");

        $response
            ->assertOk()
            ->assertJsonPath('data.0.title', null)
            ->assertJsonPath('data.1.title', 'Sprint planning')
            ->assertJsonStructure(['data' => [['title']]]);
    });

    it('isolates the chat namespace and excludes chats of other workspaces', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $otherWorkspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $firstTeam = Team::factory()->create(['project_id' => $project->getKey()]);
        $secondTeam = Team::factory()->create(['project_id' => $project->getKey()]);

        $firstChat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'team_id' => $firstTeam->getKey(),
            'created_at' => '2026-01-01 00:00:00',
        ]);
        $secondChat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'team_id' => $secondTeam->getKey(),
            'created_at' => '2026-01-02 00:00:00',
        ]);
        $foreignChat = Chat::factory()->create([
            'workspace_id' => $otherWorkspace->getKey(),
            'project_id' => $project->getKey(),
            'created_at' => '2026-01-01 00:00:00',
        ]);

        $response = $this->withToken($token)->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats");

        $response
            ->assertOk()
            ->assertJsonCount(2, 'data')
            ->assertJsonPath('data.0.id', $firstChat->getKey())
            ->assertJsonPath('data.0.team_id', $firstTeam->getKey())
            ->assertJsonPath('data.1.id', $secondChat->getKey())
            ->assertJsonPath('data.1.team_id', $secondTeam->getKey())
            ->assertJsonPath('data.0.workspace_id', $workspace->getKey())
            ->assertJsonPath('data.1.workspace_id', $workspace->getKey());

        expect(collect($response->json('data'))->pluck('id'))
            ->toHaveCount(2)
            ->not->toContain($foreignChat->getKey())
            ->toContain($firstChat->getKey())
            ->toContain($secondChat->getKey());
    });

    it('returns chats ordered deterministically by created_at and id', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $first = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'created_at' => '2026-01-01 00:00:00',
        ]);
        $second = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'created_at' => '2026-01-02 00:00:00',
        ]);
        $third = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'created_at' => '2026-01-03 00:00:00',
        ]);

        $response = $this->withToken($token)->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats");

        $response
            ->assertOk()
            ->assertJsonPath('data.0.id', $first->getKey())
            ->assertJsonPath('data.1.id', $second->getKey())
            ->assertJsonPath('data.2.id', $third->getKey());
    });

    it('returns 404 when the workspace belongs to another project', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $otherProject = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $otherProject->getKey()]);

        $response = $this->withToken($token)->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats");

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns 404 for a non-existent workspace', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->getJson('/api/v1/workspaces/wsp_doesnotexist/chats');

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $project = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);

        $response = $this->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats");

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
