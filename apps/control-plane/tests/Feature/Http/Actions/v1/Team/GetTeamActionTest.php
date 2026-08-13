<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\Team;
use App\Models\User;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

describe('Get Team endpoint', function (): void {
    it('returns a team owned by the authenticated user with members ordered by position', function (): void {
        $user = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
            'name' => 'Orchestrator',
        ]);
        $first = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'Researcher',
        ]);
        $second = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'Writer',
        ]);
        $team = Team::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'Support team',
            'description' => 'Handles support tickets',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);
        DB::table('team_agents')->insert([
            ['team_id' => $team->getKey(), 'user_id' => $user->getKey(), 'agent_definition_id' => $first->getKey(), 'position' => 1, 'role' => 'writer', 'created_at' => now(), 'updated_at' => now()],
            ['team_id' => $team->getKey(), 'user_id' => $user->getKey(), 'agent_definition_id' => $second->getKey(), 'position' => 0, 'role' => null, 'created_at' => now(), 'updated_at' => now()],
        ]);

        $response = $this->actingAs($user)->getJson("/api/v1/teams/{$team->getKey()}");

        $response
            ->assertOk()
            ->assertJsonPath('data.id', $team->getKey())
            ->assertJsonPath('data.user_id', $user->getKey())
            ->assertJsonPath('data.name', 'Support team')
            ->assertJsonPath('data.description', 'Handles support tickets')
            ->assertJsonPath('data.orchestrator_id', $orchestrator->getKey())
            ->assertJsonCount(2, 'data.members')
            ->assertJsonPath('data.members.0.agent_definition_id', $second->getKey())
            ->assertJsonPath('data.members.0.position', 0)
            ->assertJsonPath('data.members.0.name', 'Writer')
            ->assertJsonPath('data.members.1.agent_definition_id', $first->getKey())
            ->assertJsonPath('data.members.1.position', 1)
            ->assertJsonPath('data.members.1.role', 'writer')
            ->assertJsonStructure([
                'data' => [
                    'id',
                    'user_id',
                    'name',
                    'description',
                    'orchestrator_id',
                    'members',
                    'created_at',
                    'updated_at',
                ],
            ]);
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
            'name' => 'Secret team',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response = $this->actingAs($intruder)->getJson("/api/v1/teams/{$team->getKey()}");

        $response
            ->assertForbidden()
            ->assertJsonPath('error.type', 'access_denied')
            ->assertJsonMissingPath('data')
            ->assertDontSee('Secret team');
    });

    it('returns 404 for a non-existent team', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->getJson('/api/v1/teams/team_doesnotexist');

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });

    it('rejects a team route id with a foreign prefix', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->getJson('/api/v1/teams/agt_'.Str::ulid());

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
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

        $response = $this->getJson("/api/v1/teams/{$team->getKey()}");

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
