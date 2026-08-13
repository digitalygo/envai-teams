<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\Team;
use App\Models\User;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

describe('Delete Agent endpoint', function (): void {
    it('deletes an agent owned by the authenticated user and its member pivot rows', function (): void {
        $user = User::factory()->create();
        $agent = AgentDefinition::factory()->create(['user_id' => $user->getKey()]);
        $team = Team::factory()->create(['user_id' => $user->getKey()]);
        DB::table('team_agents')->insert([
            'team_id' => $team->getKey(),
            'user_id' => $user->getKey(),
            'agent_definition_id' => $agent->getKey(),
            'position' => 1,
            'role' => null,
        ]);

        $response = $this->actingAs($user)->deleteJson("/api/v1/agents/{$agent->getKey()}");

        $response->assertNoContent();

        expect(AgentDefinition::query()->find($agent->getKey()))->toBeNull();
        expect(DB::table('team_agents')->where('agent_definition_id', $agent->getKey())->count())->toBe(0);
    });

    it('returns 422 while the agent is the orchestrator of at least one team', function (): void {
        $user = User::factory()->create();
        $agent = AgentDefinition::factory()->create(['user_id' => $user->getKey()]);
        Team::factory()->create([
            'user_id' => $user->getKey(),
            'orchestrator_id' => $agent->getKey(),
        ]);

        $response = $this->actingAs($user)->deleteJson("/api/v1/agents/{$agent->getKey()}");

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.agent', ['Cannot delete an agent that is the orchestrator of at least one team.'])
            ->assertJsonMissingPath('data');

        expect(AgentDefinition::query()->find($agent->getKey()))->not->toBeNull();
    });

    it('returns 403 for an agent owned by another user', function (): void {
        $owner = User::factory()->create();
        $intruder = User::factory()->create();
        $agent = AgentDefinition::factory()->create(['user_id' => $owner->getKey()]);

        $response = $this->actingAs($intruder)->deleteJson("/api/v1/agents/{$agent->getKey()}");

        $response
            ->assertStatus(403)
            ->assertJsonPath('error.type', 'access_denied');

        expect(AgentDefinition::query()->find($agent->getKey()))->not->toBeNull();
    });

    it('returns 404 for a non-existent agent', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->deleteJson('/api/v1/agents/agt_doesnotexist');

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('rejects an agent route id with a wrong prefix', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->deleteJson('/api/v1/agents/cht_'.Str::ulid());

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $user = User::factory()->create();
        $agent = AgentDefinition::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->deleteJson("/api/v1/agents/{$agent->getKey()}");

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
