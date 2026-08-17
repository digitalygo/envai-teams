<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\Chat;
use App\Models\Team;
use App\Models\User;
use App\Models\Workspace;
use Illuminate\Support\Facades\DB;

describe('Delete Team endpoint', function (): void {
    it('deletes a team and its member pivot rows', function (): void {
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

        $response = $this->actingAs($user)->deleteJson("/api/v1/teams/{$team->getKey()}");

        $response->assertNoContent();

        expect(Team::query()->find($team->getKey()))->toBeNull();
        expect(DB::table('team_agents')->where('team_id', $team->getKey())->count())->toBe(0);
        expect(AgentDefinition::query()->find($member->getKey()))->not->toBeNull();
    });

    it('rejects deletion when the team still has chats', function (): void {
        $user = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        $team = Team::factory()->create([
            'user_id' => $user->getKey(),
            'orchestrator_id' => $orchestrator->getKey(),
        ]);
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $chat = Chat::factory()->create([
            'user_id' => $user->getKey(),
            'workspace_id' => $workspace->getKey(),
            'team_id' => $team->getKey(),
        ]);

        $response = $this->actingAs($user)->deleteJson("/api/v1/teams/{$team->getKey()}");

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonValidationErrors('team_id', 'error.details');

        expect(Team::query()->find($team->getKey()))->not->toBeNull();
        expect($chat->fresh())->not->toBeNull();
        expect($chat->fresh()->team_id)->toBe($team->getKey());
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

        $response = $this->actingAs($intruder)->deleteJson("/api/v1/teams/{$team->getKey()}");

        $response
            ->assertStatus(403)
            ->assertJsonPath('error.type', 'access_denied');

        expect(Team::query()->find($team->getKey()))->not->toBeNull();
    });

    it('returns 404 for a non-existent team', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->deleteJson('/api/v1/teams/team_doesnotexist');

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

        $response = $this->deleteJson("/api/v1/teams/{$team->getKey()}");

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
