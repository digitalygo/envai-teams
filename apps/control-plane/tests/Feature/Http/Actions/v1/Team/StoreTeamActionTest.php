<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\Team;
use App\Models\User;
use Illuminate\Support\Facades\DB;

describe('Store Team endpoint', function (): void {
    it('creates a team with only name and orchestrator', function (): void {
        $user = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);

        $response = $this->actingAs($user)->postJson('/api/v1/teams', [
            'name' => 'Support team',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.user_id', $user->getKey())
            ->assertJsonPath('data.name', 'Support team')
            ->assertJsonPath('data.description', null)
            ->assertJsonPath('data.orchestrator_id', $orchestrator->getKey())
            ->assertJsonPath('data.members', [])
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

        expect($response->json('data.id'))->toStartWith('team_');
        expect(Team::query()->where('user_id', $user->getKey())->count())->toBe(1);
        expect(DB::table('team_agents')->count())->toBe(0);
    });

    it('creates a team with members and derives positions from array order', function (): void {
        $user = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        $first = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'Researcher',
        ]);
        $second = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'Writer',
        ]);

        $response = $this->actingAs($user)->postJson('/api/v1/teams', [
            'name' => 'Full team',
            'description' => 'A team with members',
            'orchestrator_id' => $orchestrator->getKey(),
            'members' => [
                ['agent_definition_id' => $first->getKey(), 'role' => 'research'],
                ['agent_definition_id' => $second->getKey(), 'role' => null],
            ],
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.description', 'A team with members')
            ->assertJsonCount(2, 'data.members')
            ->assertJsonPath('data.members.0.agent_definition_id', $first->getKey())
            ->assertJsonPath('data.members.0.name', 'Researcher')
            ->assertJsonPath('data.members.0.position', 0)
            ->assertJsonPath('data.members.0.role', 'research')
            ->assertJsonPath('data.members.1.agent_definition_id', $second->getKey())
            ->assertJsonPath('data.members.1.position', 1)
            ->assertJsonPath('data.members.1.role', null);

        $teamId = $response->json('data.id');
        expect(DB::table('team_agents')->where('team_id', $teamId)->count())->toBe(2);
        expect(DB::table('team_agents')->where('team_id', $teamId)->where('position', 0)->value('agent_definition_id'))
            ->toBe($first->getKey());
        expect(DB::table('team_agents')->where('team_id', $teamId)->where('position', 1)->value('agent_definition_id'))
            ->toBe($second->getKey());
        expect(DB::table('team_agents')->where('team_id', $teamId)->where('position', 1)->value('role'))->toBeNull();
    });

    it('rejects a missing name', function (): void {
        $user = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);

        $response = $this->actingAs($user)->postJson('/api/v1/teams', [
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name field is required.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects a missing orchestrator', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/teams', [
            'name' => 'Orchestratorless team',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.orchestrator_id', ['The orchestrator id field is required.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects a nonexistent orchestrator', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/teams', [
            'name' => 'Ghost orchestrator team',
            'orchestrator_id' => 'agt_doesnotexist',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.orchestrator_id', ['The selected agent definition must be a primary agent owned by you.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects an orchestrator owned by another user', function (): void {
        $user = User::factory()->create();
        $other = User::factory()->create();
        $foreign = AgentDefinition::factory()->create([
            'user_id' => $other->getKey(),
            'mode' => 'primary',
        ]);

        $response = $this->actingAs($user)->postJson('/api/v1/teams', [
            'name' => 'Foreign orchestrator team',
            'orchestrator_id' => $foreign->getKey(),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.orchestrator_id', ['The selected agent definition must be a primary agent owned by you.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects an orchestrator with mode subagent', function (): void {
        $user = User::factory()->create();
        $subagent = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'subagent',
        ]);

        $response = $this->actingAs($user)->postJson('/api/v1/teams', [
            'name' => 'Subagent orchestrator team',
            'orchestrator_id' => $subagent->getKey(),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.orchestrator_id', ['The selected agent definition must be a primary agent owned by you.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects a nonexistent member', function (): void {
        $user = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);

        $response = $this->actingAs($user)->postJson('/api/v1/teams', [
            'name' => 'Ghost member team',
            'orchestrator_id' => $orchestrator->getKey(),
            'members' => [
                ['agent_definition_id' => 'agt_doesnotexist'],
            ],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonValidationErrors('members.0.agent_definition_id', 'error.details')
            ->assertJsonMissingPath('data');
    });

    it('rejects a member owned by another user', function (): void {
        $user = User::factory()->create();
        $other = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        $foreign = AgentDefinition::factory()->create([
            'user_id' => $other->getKey(),
        ]);

        $response = $this->actingAs($user)->postJson('/api/v1/teams', [
            'name' => 'Foreign member team',
            'orchestrator_id' => $orchestrator->getKey(),
            'members' => [
                ['agent_definition_id' => $foreign->getKey()],
            ],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonValidationErrors('members.0.agent_definition_id', 'error.details')
            ->assertJsonMissingPath('data');
    });

    it('rejects a member equal to the orchestrator', function (): void {
        $user = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);

        $response = $this->actingAs($user)->postJson('/api/v1/teams', [
            'name' => 'Self member team',
            'orchestrator_id' => $orchestrator->getKey(),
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
    });

    it('rejects duplicate member agent definitions in the payload', function (): void {
        $user = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        $member = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
        ]);

        $response = $this->actingAs($user)->postJson('/api/v1/teams', [
            'name' => 'Duplicate member team',
            'orchestrator_id' => $orchestrator->getKey(),
            'members' => [
                ['agent_definition_id' => $member->getKey()],
                ['agent_definition_id' => $member->getKey()],
            ],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonValidationErrors(['members.0.agent_definition_id', 'members.1.agent_definition_id'], 'error.details')
            ->assertJsonMissingPath('data');
    });

    it('rejects a duplicate name for the same owner', function (): void {
        $user = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        Team::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'Support team',
        ]);

        $response = $this->actingAs($user)->postJson('/api/v1/teams', [
            'name' => 'Support team',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name has already been taken.'])
            ->assertJsonMissingPath('data');
    });

    it('allows a name already used by another owner', function (): void {
        $user = User::factory()->create();
        $other = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        Team::factory()->create([
            'user_id' => $other->getKey(),
            'name' => 'Shared team name',
        ]);

        $response = $this->actingAs($user)->postJson('/api/v1/teams', [
            'name' => 'Shared team name',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.name', 'Shared team name');
    });

    it('rejects user_id in the payload', function (): void {
        $user = User::factory()->create();
        $other = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);

        $response = $this->actingAs($user)->postJson('/api/v1/teams', [
            'name' => 'Ownership team',
            'orchestrator_id' => $orchestrator->getKey(),
            'user_id' => $other->getKey(),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.user_id', ['The user id field is prohibited.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects an empty payload', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/teams', []);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name field is required.'])
            ->assertJsonPath('error.details.orchestrator_id', ['The orchestrator id field is required.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects explicit null for name and members', function (string $field): void {
        $user = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);

        $payload = [
            'name' => 'Null field team',
            'orchestrator_id' => $orchestrator->getKey(),
            $field => null,
        ];

        $response = $this->actingAs($user)->postJson('/api/v1/teams', $payload);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonValidationErrors($field, 'error.details')
            ->assertJsonMissingPath('data');
    })->with([
        'name' => ['name'],
        'members' => ['members'],
    ]);

    it('rejects a position inside a member entry', function (): void {
        $user = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'primary',
        ]);
        $member = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
        ]);

        $response = $this->actingAs($user)->postJson('/api/v1/teams', [
            'name' => 'Position team',
            'orchestrator_id' => $orchestrator->getKey(),
            'members' => [
                ['agent_definition_id' => $member->getKey(), 'position' => 5],
            ],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonValidationErrors('members.0.position', 'error.details')
            ->assertJsonMissingPath('data');

        expect($response->json('error.details')['members.0.position'])
            ->toBe(['The members.0.position field is prohibited.']);
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $response = $this->postJson('/api/v1/teams', [
            'name' => 'Anon team',
        ]);

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
