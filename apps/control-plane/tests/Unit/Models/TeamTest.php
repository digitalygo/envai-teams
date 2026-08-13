<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\Chat;
use App\Models\Team;
use App\Models\TeamAgent;
use App\Models\User;
use App\Models\Workspace;
use Illuminate\Support\Facades\DB;

describe('Team', function (): void {
    it('uses team_ prefix for its 31 character key', function (): void {
        $team = Team::factory()->create();

        expect($team->getKey())->toStartWith('team_');
        expect($team->getKey())->toHaveLength(31);
    });

    it('does not mass assign user_id or orchestrator_id', function (): void {
        $user = User::factory()->create();
        $agent = AgentDefinition::factory()->create(['user_id' => $user->getKey()]);

        $team = new Team([
            'name' => 'Test team',
            'user_id' => $user->getKey(),
            'orchestrator_id' => $agent->getKey(),
        ]);

        expect($team->user_id)->toBeNull();
        expect($team->orchestrator_id)->toBeNull();
    });

    it('does not mass assign user_id, team_id or agent_definition_id', function (): void {
        $user = User::factory()->create();
        $agent = AgentDefinition::factory()->create(['user_id' => $user->getKey()]);

        $member = new TeamAgent([
            'user_id' => $user->getKey(),
            'team_id' => 'team_missing',
            'agent_definition_id' => $agent->getKey(),
            'position' => 1,
        ]);

        expect($member->user_id)->toBeNull();
        expect($member->team_id)->toBeNull();
        expect($member->agent_definition_id)->toBeNull();
        expect($member->position)->toBe(1);
    });

    it('returns the owner user', function (): void {
        $user = User::factory()->create();
        $team = Team::factory()->create(['user_id' => $user->getKey()]);

        expect($team->owner->getKey())->toBe($user->getKey());
        expect($team->owner)->toBeInstanceOf(User::class);
    });

    it('returns the orchestrator agent definition', function (): void {
        $user = User::factory()->create();
        $agent = AgentDefinition::factory()->create(['user_id' => $user->getKey()]);
        $team = Team::factory()->create([
            'user_id' => $user->getKey(),
            'orchestrator_id' => $agent->getKey(),
        ]);

        expect($team->orchestrator->getKey())->toBe($agent->getKey());
        expect($team->orchestrator)->toBeInstanceOf(AgentDefinition::class);
    });

    it('returns members with pivot position and role', function (): void {
        $user = User::factory()->create();
        $team = Team::factory()->create(['user_id' => $user->getKey()]);
        $researcher = AgentDefinition::factory()->create(['user_id' => $user->getKey()]);
        $writer = AgentDefinition::factory()->create(['user_id' => $user->getKey()]);
        DB::table('team_agents')->insert([
            'team_id' => $team->getKey(),
            'user_id' => $user->getKey(),
            'agent_definition_id' => $researcher->getKey(),
            'position' => 1,
            'role' => 'researcher',
            'created_at' => now(),
            'updated_at' => now(),
        ]);
        DB::table('team_agents')->insert([
            'team_id' => $team->getKey(),
            'user_id' => $user->getKey(),
            'agent_definition_id' => $writer->getKey(),
            'position' => 2,
            'role' => null,
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        expect($team->members)->toHaveCount(2);
        expect($team->members->first()->pivot)->toBeInstanceOf(TeamAgent::class);
        expect($team->members->first()->pivot->position)->toBeInt();

        $byPosition = $team->members->keyBy(fn (AgentDefinition $member): int => $member->pivot->position);
        expect($byPosition->get(1)->getKey())->toBe($researcher->getKey());
        expect($byPosition->get(1)->pivot->role)->toBe('researcher');
        expect($byPosition->get(2)->getKey())->toBe($writer->getKey());
        expect($byPosition->get(2)->pivot->role)->toBeNull();
    });

    it('returns its chats', function (): void {
        $user = User::factory()->create();
        $team = Team::factory()->create(['user_id' => $user->getKey()]);
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $user->getKey(),
            'team_id' => $team->getKey(),
        ]);

        expect($team->chats)->toHaveCount(1);
        expect($team->chats->first())->toBeInstanceOf(Chat::class);
    });
});
