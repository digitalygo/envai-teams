<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\Team;
use App\Models\User;
use Illuminate\Support\Facades\DB;

describe('Update Team endpoint', function (): void {
    it('renames a team and leaves other fields untouched', function (): void {
        $user = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        $team = Team::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'Old name',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response = $this->actingAs($user)->putJson("/api/v1/teams/{$team->getKey()}", [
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
        $user = User::factory()->create();
        $old = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        $new = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        $team = Team::factory()->create([
            'user_id' => $user->getKey(),
            'orchestrator_id' => $old->getKey(),
        ]);

        $response = $this->actingAs($user)->putJson("/api/v1/teams/{$team->getKey()}", [
            'orchestrator_id' => $new->getKey(),
        ]);

        $response
            ->assertOk()
            ->assertJsonPath('data.orchestrator_id', $new->getKey());

        expect($team->fresh()->orchestrator_id)->toBe($new->getKey());
    });

    it('replaces members wholesale with derived positions and removes old pivot rows', function (): void {
        $user = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        $oldMember = AgentDefinition::factory()->create(['user_id' => $user->getKey()]);
        $first = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'First',
        ]);
        $second = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'Second',
        ]);
        $team = Team::factory()->create([
            'user_id' => $user->getKey(),
            'orchestrator_id' => $orchestrator->getKey(),
        ]);
        DB::table('team_agents')->insert([
            'team_id' => $team->getKey(),
            'user_id' => $user->getKey(),
            'agent_definition_id' => $oldMember->getKey(),
            'position' => 0,
            'role' => 'legacy',
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        $response = $this->actingAs($user)->putJson("/api/v1/teams/{$team->getKey()}", [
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
        $user = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        $member = AgentDefinition::factory()->create(['user_id' => $user->getKey()]);
        $team = Team::factory()->create([
            'user_id' => $user->getKey(),
            'orchestrator_id' => $orchestrator->getKey(),
        ]);
        DB::table('team_agents')->insert([
            'team_id' => $team->getKey(),
            'user_id' => $user->getKey(),
            'agent_definition_id' => $member->getKey(),
            'position' => 0,
            'role' => null,
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        $response = $this->actingAs($user)->putJson("/api/v1/teams/{$team->getKey()}", [
            'members' => [],
        ]);

        $response
            ->assertOk()
            ->assertJsonPath('data.members', []);

        expect(DB::table('team_agents')->where('team_id', $team->getKey())->count())->toBe(0);
    });

    it('rejects an invalid new orchestrator', function (): void {
        $user = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        $subagent = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'subagent',
        ]);
        $team = Team::factory()->create([
            'user_id' => $user->getKey(),
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response = $this->actingAs($user)->putJson("/api/v1/teams/{$team->getKey()}", [
            'orchestrator_id' => $subagent->getKey(),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.orchestrator_id', ['The selected agent definition must be a primary agent owned by you.'])
            ->assertJsonMissingPath('data');

        expect($team->fresh()->orchestrator_id)->toBe($orchestrator->getKey());
    });

    it('rejects a payload with no updatable fields', function (): void {
        $user = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        $team = Team::factory()->create([
            'user_id' => $user->getKey(),
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response = $this->actingAs($user)->putJson("/api/v1/teams/{$team->getKey()}", []);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        expect($response->json('error.details.name.0'))->toContain('required when none of');
    });

    it('rejects explicit null for name and orchestrator_id', function (string $field): void {
        $user = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        $team = Team::factory()->create([
            'user_id' => $user->getKey(),
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response = $this->actingAs($user)->putJson("/api/v1/teams/{$team->getKey()}", [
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

    it('rejects a duplicate name owned by the same user', function (): void {
        $user = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        $team = Team::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'Current name',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);
        Team::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'Taken name',
        ]);

        $response = $this->actingAs($user)->putJson("/api/v1/teams/{$team->getKey()}", [
            'name' => 'Taken name',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name has already been taken.']);
    });

    it('rejects a member equal to the orchestrator on update', function (): void {
        $user = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        $team = Team::factory()->create([
            'user_id' => $user->getKey(),
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response = $this->actingAs($user)->putJson("/api/v1/teams/{$team->getKey()}", [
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
        $user = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        $member = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        $team = Team::factory()->create([
            'user_id' => $user->getKey(),
            'orchestrator_id' => $orchestrator->getKey(),
        ]);
        DB::table('team_agents')->insert([
            'team_id' => $team->getKey(),
            'user_id' => $user->getKey(),
            'agent_definition_id' => $member->getKey(),
            'position' => 0,
            'role' => null,
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        $response = $this->actingAs($user)->putJson("/api/v1/teams/{$team->getKey()}", [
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
        $user = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        $newOrchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        $member = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        $team = Team::factory()->create([
            'user_id' => $user->getKey(),
            'orchestrator_id' => $orchestrator->getKey(),
        ]);
        DB::table('team_agents')->insert([
            'team_id' => $team->getKey(),
            'user_id' => $user->getKey(),
            'agent_definition_id' => $member->getKey(),
            'position' => 0,
            'role' => null,
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        $response = $this->actingAs($user)->putJson("/api/v1/teams/{$team->getKey()}", [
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
        $user = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        $newOrchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        $team = Team::factory()->create([
            'user_id' => $user->getKey(),
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response = $this->actingAs($user)->putJson("/api/v1/teams/{$team->getKey()}", [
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

    it('returns 403 for a team owned by another user', function (): void {
        $owner = User::factory()->create();
        $intruder = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $owner->getKey(),
            'mode' => 'primary',
        ]);
        $team = Team::factory()->create([
            'user_id' => $owner->getKey(),
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response = $this->actingAs($intruder)->putJson("/api/v1/teams/{$team->getKey()}", [
            'name' => 'Hijacked',
        ]);

        $response
            ->assertStatus(403)
            ->assertJsonPath('error.type', 'access_denied')
            ->assertJsonMissingPath('data');

        expect($team->fresh()->name)->not->toBe('Hijacked');
    });

    it('returns 404 for a non-existent team', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->putJson('/api/v1/teams/team_doesnotexist', [
            'name' => 'New name',
        ]);

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $user = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        $team = Team::factory()->create([
            'user_id' => $user->getKey(),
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
