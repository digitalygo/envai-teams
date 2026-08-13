<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\Team;
use App\Models\User;
use Illuminate\Support\Facades\DB;

describe('Index Team endpoint', function (): void {
    it('lists only the teams owned by the authenticated user with members included', function (): void {
        $user = User::factory()->create();
        $other = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        $member = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'Researcher',
        ]);
        $own = Team::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'My team',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);
        $foreignOrchestrator = AgentDefinition::factory()->create([
            'user_id' => $other->getKey(),
            'mode' => 'primary',
        ]);
        Team::factory()->create([
            'user_id' => $other->getKey(),
            'name' => 'Secret team',
            'orchestrator_id' => $foreignOrchestrator->getKey(),
        ]);
        DB::table('team_agents')->insert([
            'team_id' => $own->getKey(),
            'user_id' => $user->getKey(),
            'agent_definition_id' => $member->getKey(),
            'position' => 0,
            'role' => 'research',
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        $response = $this->actingAs($user)->getJson('/api/v1/teams');

        $response
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $own->getKey())
            ->assertJsonPath('data.0.user_id', $user->getKey())
            ->assertJsonPath('data.0.members.0.agent_definition_id', $member->getKey())
            ->assertJsonPath('data.0.members.0.position', 0)
            ->assertDontSee('Secret team');
    });

    it('returns teams ordered deterministically by created_at and id', function (): void {
        $user = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        $first = Team::factory()->create([
            'user_id' => $user->getKey(),
            'created_at' => '2026-01-01 00:00:00',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);
        $second = Team::factory()->create([
            'user_id' => $user->getKey(),
            'created_at' => '2026-01-02 00:00:00',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);
        $third = Team::factory()->create([
            'user_id' => $user->getKey(),
            'created_at' => '2026-01-03 00:00:00',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response = $this->actingAs($user)->getJson('/api/v1/teams');

        $response
            ->assertOk()
            ->assertJsonPath('data.0.id', $first->getKey())
            ->assertJsonPath('data.1.id', $second->getKey())
            ->assertJsonPath('data.2.id', $third->getKey());
    });

    it('returns an empty collection when the user owns no teams', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->getJson('/api/v1/teams');

        $response
            ->assertOk()
            ->assertJsonCount(0, 'data');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $response = $this->getJson('/api/v1/teams');

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
