<?php

declare(strict_types=1);

use App\Actions\v1\Team\StoreTeamAction;
use App\Models\AgentDefinition;
use App\Models\Project;
use App\Models\Team;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Support\Facades\DB;
use Illuminate\Validation\ValidationException;

describe('Store Team endpoint', function (): void {
    it('creates a team with only name and orchestrator', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);

        $response = $this->withToken($token)->postJson('/api/v1/teams', [
            'name' => 'Support team',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.project_id', $project->getKey())
            ->assertJsonPath('data.name', 'Support team')
            ->assertJsonPath('data.description', null)
            ->assertJsonPath('data.orchestrator_id', $orchestrator->getKey())
            ->assertJsonPath('data.members', [])
            ->assertJsonStructure([
                'data' => [
                    'id',
                    'project_id',
                    'name',
                    'description',
                    'orchestrator_id',
                    'members',
                    'created_at',
                    'updated_at',
                ],
            ]);

        expect($response->json('data.id'))->toStartWith('team_');
        expect(Team::query()->where('project_id', $project->getKey())->count())->toBe(1);
        expect(DB::table('team_agents')->count())->toBe(0);
    });

    it('creates a team with members and derives positions from array order', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $first = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'Researcher',
        ]);
        $second = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'Writer',
        ]);

        $response = $this->withToken($token)->postJson('/api/v1/teams', [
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
        $project = Project::factory()->create();
        $token = projectToken($project);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);

        $response = $this->withToken($token)->postJson('/api/v1/teams', [
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name field is required.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects a missing orchestrator', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->postJson('/api/v1/teams', [
            'name' => 'Orchestratorless team',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.orchestrator_id', ['The orchestrator id field is required.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects a nonexistent orchestrator', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->postJson('/api/v1/teams', [
            'name' => 'Ghost orchestrator team',
            'orchestrator_id' => 'agt_doesnotexist',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.orchestrator_id', ['The selected agent definition must be a primary agent of this project.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects an orchestrator of another project', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $other = Project::factory()->create();
        $foreign = AgentDefinition::factory()->create([
            'project_id' => $other->getKey(),
            'mode' => 'primary',
        ]);

        $response = $this->withToken($token)->postJson('/api/v1/teams', [
            'name' => 'Foreign orchestrator team',
            'orchestrator_id' => $foreign->getKey(),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.orchestrator_id', ['The selected agent definition must be a primary agent of this project.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects an orchestrator with mode subagent', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $subagent = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'subagent',
        ]);

        $response = $this->withToken($token)->postJson('/api/v1/teams', [
            'name' => 'Subagent orchestrator team',
            'orchestrator_id' => $subagent->getKey(),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.orchestrator_id', ['The selected agent definition must be a primary agent of this project.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects a nonexistent member', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);

        $response = $this->withToken($token)->postJson('/api/v1/teams', [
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

    it('rejects a soft-deleted orchestrator or member', function (): void {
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
        $deletedOrchestrator->delete();
        $deletedMember->delete();

        $this->withToken($token)->postJson('/api/v1/teams', [
            'name' => 'Deleted orchestrator team',
            'orchestrator_id' => $deletedOrchestrator->getKey(),
        ])->assertStatus(422)->assertJsonValidationErrors('orchestrator_id', 'error.details');

        $this->withToken($token)->postJson('/api/v1/teams', [
            'name' => 'Deleted member team',
            'orchestrator_id' => $orchestrator->getKey(),
            'members' => [['agent_definition_id' => $deletedMember->getKey()]],
        ])->assertStatus(422)->assertJsonValidationErrors('members.0.agent_definition_id', 'error.details');

        expect(Team::query()->count())->toBe(0);
    });

    it('rejects a stale orchestrator or member inside the action transaction', function (): void {
        $project = Project::factory()->create();
        $context = ProjectContext::forJob($project->getKey(), null, null);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);

        expect(fn () => app(StoreTeamAction::class)->handle(collect([
            'name' => 'Stale orchestrator team',
            'orchestrator_id' => 'agt_doesnotexist',
            'members' => [],
        ]), $context))->toThrow(ValidationException::class);

        expect(fn () => app(StoreTeamAction::class)->handle(collect([
            'name' => 'Stale member team',
            'orchestrator_id' => $orchestrator->getKey(),
            'members' => [['agent_definition_id' => 'agt_doesnotexist']],
        ]), $context))->toThrow(ValidationException::class);

        expect(Team::query()->count())->toBe(0);
    });

    it('rejects a member of another project', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $other = Project::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $foreign = AgentDefinition::factory()->create([
            'project_id' => $other->getKey(),
        ]);

        $response = $this->withToken($token)->postJson('/api/v1/teams', [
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
        $project = Project::factory()->create();
        $token = projectToken($project);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);

        $response = $this->withToken($token)->postJson('/api/v1/teams', [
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
        $project = Project::factory()->create();
        $token = projectToken($project);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $member = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
        ]);

        $response = $this->withToken($token)->postJson('/api/v1/teams', [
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

    it('rejects a duplicate name in the same project', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        Team::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'Support team',
        ]);

        $response = $this->withToken($token)->postJson('/api/v1/teams', [
            'name' => 'Support team',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name has already been taken.'])
            ->assertJsonMissingPath('data');
    });

    it('allows a name already used by another project', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $other = Project::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        Team::factory()->create([
            'project_id' => $other->getKey(),
            'name' => 'Shared team name',
        ]);

        $response = $this->withToken($token)->postJson('/api/v1/teams', [
            'name' => 'Shared team name',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.name', 'Shared team name');
    });

    it('rejects project_id, created_by_user_id and user_id in the payload', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $other = Project::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);

        $response = $this->withToken($token)->postJson('/api/v1/teams', [
            'name' => 'Ownership team',
            'orchestrator_id' => $orchestrator->getKey(),
            'project_id' => $other->getKey(),
            'created_by_user_id' => 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV',
            'user_id' => 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.project_id', ['The project id field is prohibited.'])
            ->assertJsonPath('error.details.created_by_user_id', ['The created by user id field is prohibited.'])
            ->assertJsonPath('error.details.user_id', ['The user id field is prohibited.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects an empty payload', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->postJson('/api/v1/teams', []);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name field is required.'])
            ->assertJsonPath('error.details.orchestrator_id', ['The orchestrator id field is required.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects explicit null for name and members', function (string $field): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);

        $payload = [
            'name' => 'Null field team',
            'orchestrator_id' => $orchestrator->getKey(),
            $field => null,
        ];

        $response = $this->withToken($token)->postJson('/api/v1/teams', $payload);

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
        $project = Project::factory()->create();
        $token = projectToken($project);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $member = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
        ]);

        $response = $this->withToken($token)->postJson('/api/v1/teams', [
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
