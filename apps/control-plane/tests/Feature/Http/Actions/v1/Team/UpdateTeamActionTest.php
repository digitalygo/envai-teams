<?php

declare(strict_types=1);

use App\Actions\v1\Team\UpdateTeamAction;
use App\Models\AgentDefinition;
use App\Models\Project;
use App\Models\Team;
use Illuminate\Support\Facades\DB;
use Illuminate\Validation\ValidationException;

describe('Update Team endpoint', function (): void {
    it('renames a team and leaves other fields untouched', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $team = Team::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'Old name',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response = $this->withToken($token)->putJson("/api/v1/teams/{$team->getKey()}", [
            'name' => 'New name',
        ]);

        $response
            ->assertOk()
            ->assertJsonPath('data.id', $team->getKey())
            ->assertJsonPath('data.name', 'New name')
            ->assertJsonPath('data.orchestrator_id', $orchestrator->getKey());

        expect($team->fresh()->name)->toBe('New name');
    });

    it('changes the orchestrator to another primary agent', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $old = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $new = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $team = Team::factory()->create([
            'project_id' => $project->getKey(),
            'orchestrator_id' => $old->getKey(),
        ]);

        $response = $this->withToken($token)->putJson("/api/v1/teams/{$team->getKey()}", [
            'orchestrator_id' => $new->getKey(),
        ]);

        $response
            ->assertOk()
            ->assertJsonPath('data.orchestrator_id', $new->getKey());

        expect($team->fresh()->orchestrator_id)->toBe($new->getKey());
    });

    it('replaces members wholesale with derived positions and removes old pivot rows', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $oldMember = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);
        $first = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'First',
        ]);
        $second = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'Second',
        ]);
        $team = Team::factory()->create([
            'project_id' => $project->getKey(),
            'orchestrator_id' => $orchestrator->getKey(),
        ]);
        DB::table('team_agents')->insert([
            'team_id' => $team->getKey(),
            'project_id' => $project->getKey(),
            'agent_definition_id' => $oldMember->getKey(),
            'position' => 0,
            'role' => 'legacy',
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        $response = $this->withToken($token)->putJson("/api/v1/teams/{$team->getKey()}", [
            'members' => [
                ['agent_definition_id' => $first->getKey(), 'role' => 'research'],
                ['agent_definition_id' => $second->getKey(), 'role' => null],
            ],
        ]);

        $response
            ->assertOk()
            ->assertJsonCount(2, 'data.members')
            ->assertJsonPath('data.members.0.agent_definition_id', $first->getKey())
            ->assertJsonPath('data.members.0.position', 0)
            ->assertJsonPath('data.members.0.role', 'research')
            ->assertJsonPath('data.members.1.agent_definition_id', $second->getKey())
            ->assertJsonPath('data.members.1.position', 1)
            ->assertJsonPath('data.members.1.role', null);

        expect(DB::table('team_agents')->where('team_id', $team->getKey())->count())->toBe(2);
        expect(DB::table('team_agents')->where('team_id', $team->getKey())->where('agent_definition_id', $oldMember->getKey())->count())->toBe(0);
        expect(DB::table('team_agents')->where('team_id', $team->getKey())->where('position', 1)->value('role'))->toBeNull();
    });

    it('clears all members when an empty array is sent', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $member = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create([
            'project_id' => $project->getKey(),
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

        $response = $this->withToken($token)->putJson("/api/v1/teams/{$team->getKey()}", [
            'members' => [],
        ]);

        $response
            ->assertOk()
            ->assertJsonPath('data.members', []);

        expect(DB::table('team_agents')->where('team_id', $team->getKey())->count())->toBe(0);
    });

    it('rejects an invalid new orchestrator', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $subagent = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'subagent',
        ]);
        $team = Team::factory()->create([
            'project_id' => $project->getKey(),
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response = $this->withToken($token)->putJson("/api/v1/teams/{$team->getKey()}", [
            'orchestrator_id' => $subagent->getKey(),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.orchestrator_id', ['The selected agent definition must be a primary agent of this project.'])
            ->assertJsonMissingPath('data');

        expect($team->fresh()->orchestrator_id)->toBe($orchestrator->getKey());
    });

    it('rejects a soft-deleted orchestrator or member on update', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $deletedOrchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $deletedMember = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create([
            'project_id' => $project->getKey(),
            'orchestrator_id' => $orchestrator->getKey(),
        ]);
        $deletedOrchestrator->delete();
        $deletedMember->delete();

        $this->withToken($token)->putJson("/api/v1/teams/{$team->getKey()}", [
            'orchestrator_id' => $deletedOrchestrator->getKey(),
        ])->assertStatus(422)->assertJsonValidationErrors('orchestrator_id', 'error.details');

        $this->withToken($token)->putJson("/api/v1/teams/{$team->getKey()}", [
            'members' => [['agent_definition_id' => $deletedMember->getKey()]],
        ])->assertStatus(422)->assertJsonValidationErrors('members.0.agent_definition_id', 'error.details');

        expect($team->fresh()->orchestrator_id)->toBe($orchestrator->getKey());
    });

    it('rejects a stale orchestrator or member inside the action transaction', function (): void {
        $project = Project::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $team = Team::factory()->create([
            'project_id' => $project->getKey(),
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        expect(fn () => app(UpdateTeamAction::class)->handle(collect([
            'orchestrator_id' => 'agt_doesnotexist',
        ]), $team))->toThrow(ValidationException::class);

        expect(fn () => app(UpdateTeamAction::class)->handle(collect([
            'members' => [['agent_definition_id' => 'agt_doesnotexist']],
        ]), $team))->toThrow(ValidationException::class);

        expect($team->fresh()->orchestrator_id)->toBe($orchestrator->getKey());
    });

    it('rejects a payload with no updatable fields', function (): void {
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

        $response = $this->withToken($token)->putJson("/api/v1/teams/{$team->getKey()}", []);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        expect($response->json('error.details.name.0'))->toContain('required when none of');
    });

    it('rejects explicit null for name and orchestrator_id', function (string $field): void {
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

        $response = $this->withToken($token)->putJson("/api/v1/teams/{$team->getKey()}", [
            $field => null,
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonValidationErrors($field, 'error.details')
            ->assertJsonMissingPath('data');
    })->with([
        'name' => ['name'],
        'orchestrator_id' => ['orchestrator_id'],
    ]);

    it('rejects a duplicate name in the same project', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $team = Team::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'Current name',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);
        Team::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'Taken name',
        ]);

        $response = $this->withToken($token)->putJson("/api/v1/teams/{$team->getKey()}", [
            'name' => 'Taken name',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name has already been taken.']);
    });

    it('rejects a member equal to the orchestrator on update', function (): void {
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

        $response = $this->withToken($token)->putJson("/api/v1/teams/{$team->getKey()}", [
            'members' => [
                ['agent_definition_id' => $orchestrator->getKey()],
            ],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonValidationErrors('members.0.agent_definition_id', 'error.details')
            ->assertJsonMissingPath('data');

        expect($response->json('error.details')['members.0.agent_definition_id'])
            ->toBe(['The member agent definition cannot be the team orchestrator.']);

        expect(DB::table('team_agents')->where('team_id', $team->getKey())->count())->toBe(0);
    });

    it('rejects an orchestrator change to a persisted member when members are omitted', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $member = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $team = Team::factory()->create([
            'project_id' => $project->getKey(),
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

        $response = $this->withToken($token)->putJson("/api/v1/teams/{$team->getKey()}", [
            'orchestrator_id' => $member->getKey(),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.orchestrator_id', ['The orchestrator agent definition cannot be a member of the team.'])
            ->assertJsonMissingPath('data');

        expect($team->fresh()->orchestrator_id)->toBe($orchestrator->getKey());
        expect(DB::table('team_agents')->where('team_id', $team->getKey())->count())->toBe(1);
    });

    it('keeps persisted members when the orchestrator changes without members', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $newOrchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $member = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $team = Team::factory()->create([
            'project_id' => $project->getKey(),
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

        $response = $this->withToken($token)->putJson("/api/v1/teams/{$team->getKey()}", [
            'orchestrator_id' => $newOrchestrator->getKey(),
        ]);

        $response
            ->assertOk()
            ->assertJsonPath('data.orchestrator_id', $newOrchestrator->getKey());

        expect($team->fresh()->orchestrator_id)->toBe($newOrchestrator->getKey());
        expect(DB::table('team_agents')->where('team_id', $team->getKey())->count())->toBe(1);
        expect(DB::table('team_agents')->where('team_id', $team->getKey())->where('agent_definition_id', $member->getKey())->count())->toBe(1);
    });

    it('rejects a members replacement containing the new orchestrator on update', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $newOrchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $team = Team::factory()->create([
            'project_id' => $project->getKey(),
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response = $this->withToken($token)->putJson("/api/v1/teams/{$team->getKey()}", [
            'orchestrator_id' => $newOrchestrator->getKey(),
            'members' => [
                ['agent_definition_id' => $newOrchestrator->getKey(), 'role' => 'research'],
            ],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonValidationErrors('members.0.agent_definition_id', 'error.details')
            ->assertJsonMissingPath('data');

        expect($response->json('error.details')['members.0.agent_definition_id'])
            ->toBe(['The member agent definition cannot be the team orchestrator.']);

        expect($team->fresh()->orchestrator_id)->toBe($orchestrator->getKey());
        expect(DB::table('team_agents')->where('team_id', $team->getKey())->count())->toBe(0);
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

        $response = $this->withToken($intruderToken)->putJson("/api/v1/teams/{$team->getKey()}", [
            'name' => 'Hijacked',
        ]);

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');

        expect($team->fresh()->name)->not->toBe('Hijacked');
    });

    it('returns 404 for a non-existent team', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->putJson('/api/v1/teams/team_doesnotexist', [
            'name' => 'New name',
        ]);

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

        $response = $this->putJson("/api/v1/teams/{$team->getKey()}", [
            'name' => 'New name',
        ]);

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
