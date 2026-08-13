<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\LlmModel;
use App\Models\ModelDefault;
use App\Models\Team;
use App\Models\User;

describe('Index Model endpoint', function (): void {
    beforeEach(function (): void {
        ModelDefault::query()->delete();
        LlmModel::query()->delete();
    });

    it('lists visible llm models with lifecycle flags and excludes removed ones', function (): void {
        $user = User::factory()->create();
        $current = LlmModel::factory()->create([
            'id' => 'openai/gpt-5-mini',
            'provider' => 'openai',
            'released_at' => '2025-10-15 00:00:00',
        ]);
        $deprecated = LlmModel::factory()->deprecated()->create([
            'id' => 'anthropic/claude-sonnet-4',
            'provider' => 'anthropic',
            'released_at' => '2025-05-21 00:00:00',
        ]);
        LlmModel::factory()->removed()->create([
            'id' => 'openai/gpt-4o',
            'provider' => 'openai',
        ]);

        $response = $this->actingAs($user)->getJson('/api/v1/models');

        $response
            ->assertOk()
            ->assertJsonPath('object', 'list')
            ->assertJsonPath('data.0.id', 'anthropic/claude-sonnet-4')
            ->assertJsonPath('data.0.object', 'model')
            ->assertJsonPath('data.0.type', 'llm')
            ->assertJsonPath('data.0.owned_by', 'anthropic')
            ->assertJsonPath('data.0.created', $deprecated->released_at->getTimestamp())
            ->assertJsonPath('data.0.deprecated', true)
            ->assertJsonPath('data.0.sunset_at', $deprecated->sunset_at->toISOString())
            ->assertJsonPath('data.1.id', 'openai/gpt-5-mini')
            ->assertJsonPath('data.1.type', 'llm')
            ->assertJsonPath('data.1.deprecated', false)
            ->assertJsonPath('data.1.sunset_at', null)
            ->assertJsonPath('data.1.created', $current->released_at->getTimestamp())
            ->assertDontSee('openai/gpt-4o');
    });

    it('includes the synthetic default team entry first among team entries', function (): void {
        $user = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
        ]);
        $team = Team::factory()->create([
            'user_id' => $user->getKey(),
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response = $this->actingAs($user)->getJson('/api/v1/models');

        $response
            ->assertOk()
            ->assertJsonPath('data.0.id', 'envai-team-default')
            ->assertJsonPath('data.0.object', 'model')
            ->assertJsonPath('data.0.type', 'team')
            ->assertJsonPath('data.0.owned_by', 'envai')
            ->assertJsonPath('data.0.team_id', null)
            ->assertJsonPath('data.0.deprecated', false)
            ->assertJsonPath('data.0.sunset_at', null)
            ->assertJsonPath('data.1.id', $team->getKey())
            ->assertJsonPath('data.1.type', 'team')
            ->assertJsonPath('data.1.owned_by', 'envai')
            ->assertJsonPath('data.1.team_id', $team->getKey())
            ->assertJsonPath('data.1.created', $team->created_at->getTimestamp())
            ->assertJsonPath('data.1.deprecated', false)
            ->assertJsonPath('data.1.sunset_at', null);
    });

    it('orders llm entries by id, then the synthetic entry, then teams by created_at and id', function (): void {
        $user = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
        ]);
        LlmModel::factory()->create(['id' => 'openai/gpt-5-mini']);
        LlmModel::factory()->create(['id' => 'anthropic/claude-sonnet-4-5']);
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

        $response = $this->actingAs($user)->getJson('/api/v1/models');

        $response
            ->assertOk()
            ->assertJsonPath('data.0.id', 'anthropic/claude-sonnet-4-5')
            ->assertJsonPath('data.1.id', 'openai/gpt-5-mini')
            ->assertJsonPath('data.2.id', 'envai-team-default')
            ->assertJsonPath('data.3.id', $first->getKey())
            ->assertJsonPath('data.4.id', $second->getKey());
    });

    it('exposes the role defaults from models_defaults', function (): void {
        $user = User::factory()->create();
        $orchestratorModel = LlmModel::factory()->create(['id' => 'anthropic/claude-sonnet-4-5']);
        $subagentModel = LlmModel::factory()->create(['id' => 'openai/gpt-5-mini']);
        ModelDefault::factory()->create([
            'role' => 'orchestrator',
            'model_id' => $orchestratorModel->getKey(),
        ]);
        ModelDefault::factory()->create([
            'role' => 'subagent',
            'model_id' => $subagentModel->getKey(),
        ]);

        $response = $this->actingAs($user)->getJson('/api/v1/models');

        $response
            ->assertOk()
            ->assertJsonPath('defaults.orchestrator', 'anthropic/claude-sonnet-4-5')
            ->assertJsonPath('defaults.subagent', 'openai/gpt-5-mini');
    });

    it('never includes teams owned by other users', function (): void {
        $user = User::factory()->create();
        $other = User::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'user_id' => $other->getKey(),
        ]);
        Team::factory()->create([
            'user_id' => $other->getKey(),
            'name' => 'Secret team',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response = $this->actingAs($user)->getJson('/api/v1/models');

        $response
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', 'envai-team-default')
            ->assertDontSee('Secret team');
    });

    it('matches the documented response shape', function (): void {
        $user = User::factory()->create();
        $model = LlmModel::factory()->create();
        ModelDefault::factory()->create([
            'role' => 'orchestrator',
            'model_id' => $model->getKey(),
        ]);
        ModelDefault::factory()->create([
            'role' => 'subagent',
            'model_id' => $model->getKey(),
        ]);

        $response = $this->actingAs($user)->getJson('/api/v1/models');

        $response
            ->assertOk()
            ->assertJsonPath('data.0.created', $model->released_at->getTimestamp())
            ->assertJsonMissingPath('data.1.created')
            ->assertJsonStructure([
                'object',
                'data' => [
                    '*' => [
                        'id',
                        'object',
                        'type',
                        'owned_by',
                        'deprecated',
                        'sunset_at',
                    ],
                ],
                'defaults' => [
                    'orchestrator',
                    'subagent',
                ],
            ]);
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $response = $this->getJson('/api/v1/models');

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
