<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\Chat;
use App\Models\Project;
use App\Models\Team;
use App\Models\Workspace;
use Illuminate\Support\Facades\DB;

describe('Delete Team endpoint', function (): void {
    it('deletes a team and its member pivot rows', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $member = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create([
            'project_id' => $project->getKey(),
            'description' => 'description-marker',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);
        DB::table('team_agents')->insert([
            'team_id' => $team->getKey(),
            'project_id' => $project->getKey(),
            'agent_definition_id' => $member->getKey(),
            'position' => 0,
            'role' => null,
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        $response = $this->withToken($token)->deleteJson("/api/v1/teams/{$team->getKey()}");

        $response->assertNoContent();

        expect(Team::query()->find($team->getKey()))->toBeNull();

        $tombstone = Team::withTrashed()->findOrFail($team->getKey());

        expect((string) $tombstone->name)->toBe('deleted-'.$team->getKey())
            ->and($tombstone->description)->toBeNull()
            ->and($tombstone->project_id)->toBe($project->getKey())
            ->and($tombstone->created_by_user_id)->toBe($team->created_by_user_id)
            ->and($tombstone->orchestrator_id)->toBe($orchestrator->getKey())
            ->and(json_encode($tombstone->getAttributes(), JSON_THROW_ON_ERROR))->not->toContain('description-marker');
        expect(DB::table('team_agents')->where('team_id', $team->getKey())->count())->toBe(0);
        expect(AgentDefinition::query()->find($member->getKey()))->not->toBeNull();
    });

    it('rejects deletion when the team still has chats', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $team = Team::factory()->create([
            'project_id' => $project->getKey(),
            'orchestrator_id' => $orchestrator->getKey(),
        ]);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $chat = Chat::factory()->create([
            'project_id' => $project->getKey(),
            'workspace_id' => $workspace->getKey(),
            'team_id' => $team->getKey(),
        ]);

        $response = $this->withToken($token)->deleteJson("/api/v1/teams/{$team->getKey()}");

        $response
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'conflict')
            ->assertJsonMissingPath('data');

        expect(Team::query()->find($team->getKey()))->not->toBeNull();
        expect($chat->fresh())->not->toBeNull();
        expect($chat->fresh()->team_id)->toBe($team->getKey());
    });

    it('returns 404 for a team of another project', function (): void {
        $owner = Project::factory()->create();
        $intruder = Project::factory()->create();
        $intruderToken = projectToken($intruder);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $owner->getKey(),
            'mode' => 'primary',
        ]);
        $team = Team::factory()->create([
            'project_id' => $owner->getKey(),
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response = $this->withToken($intruderToken)->deleteJson("/api/v1/teams/{$team->getKey()}");

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');

        expect(Team::query()->find($team->getKey()))->not->toBeNull();
    });

    it('returns 404 for a non-existent team', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->deleteJson('/api/v1/teams/team_doesnotexist');

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $team = Team::factory()->create([
            'project_id' => $project->getKey(),
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response = $this->deleteJson("/api/v1/teams/{$team->getKey()}");

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
