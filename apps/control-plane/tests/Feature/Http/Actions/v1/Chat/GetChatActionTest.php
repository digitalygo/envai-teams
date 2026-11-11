<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\Project;
use App\Models\Team;
use App\Models\Workspace;
use Illuminate\Support\Str;

describe('Get Chat endpoint', function (): void {
    it('returns a chat inside a workspace of the project', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'team_id' => $team->getKey(),
        ]);

        $response = $this->withToken($token)->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}");

        $response
            ->assertOk()
            ->assertJsonPath('data.id', $chat->getKey())
            ->assertJsonPath('data.workspace_id', $workspace->getKey())
            ->assertJsonPath('data.project_id', $project->getKey())
            ->assertJsonPath('data.team_id', $team->getKey())
            ->assertJsonPath('data.title', null)
            ->assertJsonStructure([
                'data' => [
                    'id',
                    'workspace_id',
                    'project_id',
                    'created_by_user_id',
                    'team_id',
                    'title',
                    'created_at',
                    'updated_at',
                ],
            ]);
    });

    it('returns the persisted title string for a titled chat', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'team_id' => $team->getKey(),
        ]);
        $chat->title = 'Roadmap recap';
        $chat->save();

        $response = $this->withToken($token)->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}");

        $response
            ->assertOk()
            ->assertJsonPath('data.title', 'Roadmap recap');
    });

    it('denies access to a chat through a sibling workspace via scoped binding', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $otherWorkspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'team_id' => $team->getKey(),
        ]);

        $response = $this->withToken($token)->getJson("/api/v1/workspaces/{$otherWorkspace->getKey()}/chats/{$chat->getKey()}");

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');

        $this->withToken($token)->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}")
            ->assertOk()
            ->assertJsonPath('data.id', $chat->getKey())
            ->assertJsonPath('data.workspace_id', $workspace->getKey());
    });

    it('returns 404 when the chat belongs to another project', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $otherProject = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $otherProject->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $otherProject->getKey(),
        ]);

        $response = $this->withToken($token)->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}");

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns the correct chat detail per chat id inside the same workspace namespace', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $firstTeam = Team::factory()->create(['project_id' => $project->getKey()]);
        $secondTeam = Team::factory()->create(['project_id' => $project->getKey()]);
        $firstChat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'team_id' => $firstTeam->getKey(),
        ]);
        $secondChat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'team_id' => $secondTeam->getKey(),
        ]);

        $this->withToken($token)->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$firstChat->getKey()}")
            ->assertOk()
            ->assertJsonPath('data.id', $firstChat->getKey())
            ->assertJsonPath('data.team_id', $firstTeam->getKey());

        $this->withToken($token)->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$secondChat->getKey()}")
            ->assertOk()
            ->assertJsonPath('data.id', $secondChat->getKey())
            ->assertJsonPath('data.team_id', $secondTeam->getKey());
    });

    it('returns 404 for a non-existent chat', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);

        $response = $this->withToken($token)->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/cht_doesnotexist");

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });

    it('rejects a chat route id with a foreign wsp_ prefix', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);

        $response = $this->withToken($token)->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/wsp_".Str::ulid());

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $project = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
        ]);

        $response = $this->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}");

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
