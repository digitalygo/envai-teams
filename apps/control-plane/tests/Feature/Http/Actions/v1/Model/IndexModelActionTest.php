<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\LlmModel;
use App\Models\ModelDefault;
use App\Models\Project;
use App\Models\Team;
use App\Models\User;
use Illuminate\Support\Facades\Cache;
use Tests\Support\BillingFixtures;
use Tests\Support\BillingMedianFixtures;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class, BillingFixtures::class, BillingMedianFixtures::class);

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
            'catalog_metadata' => ['routing_only' => [], 'open_weights' => false],
        ]);
        $deprecated = LlmModel::factory()->deprecated()->create([
            'id' => 'anthropic/claude-sonnet-4',
            'provider' => 'anthropic',
            'released_at' => '2025-05-21 00:00:00',
            'catalog_metadata' => ['routing_only' => ['anthropic']],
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
            ->assertJsonPath('data.0.routing_only', ['anthropic'])
            ->assertJsonPath('data.0.open_weights', null)
            ->assertJsonPath('data.0.owned_by', 'anthropic')
            ->assertJsonPath('data.0.created', $deprecated->released_at->getTimestamp())
            ->assertJsonPath('data.0.deprecated', true)
            ->assertJsonPath('data.0.selectable', false)
            ->assertJsonPath('data.0.sunset_at', $deprecated->sunset_at->toISOString())
            ->assertJsonPath('data.1.id', 'openai/gpt-5-mini')
            ->assertJsonPath('data.1.routing_only', [])
            ->assertJsonPath('data.1.open_weights', false)
            ->assertJsonPath('data.1.type', 'llm')
            ->assertJsonPath('data.1.deprecated', false)
            ->assertJsonPath('data.1.selectable', false)
            ->assertJsonPath('data.1.sunset_at', null)
            ->assertJsonPath('data.1.created', $current->released_at->getTimestamp())
            ->assertDontSee('openai/gpt-4o');
    });

    it('exposes only authoritative concrete reasoning efforts supported by the model route', function (): void {
        $user = User::factory()->create();
        $fixtures = [
            'vendor/01-optional' => [['tools', 'reasoning'], ['supported_efforts' => ['max', 'high', 'none'], 'mandatory' => false], ['max', 'high', 'none']],
            'vendor/02-required' => [['tools', 'reasoning'], ['supported_efforts' => ['none', 'low', 'max'], 'mandatory' => true], ['low', 'max']],
            'vendor/03-route-no-reasoning' => [['tools'], ['supported_efforts' => ['high']], []],
            'vendor/04-unknown' => [['tools', 'reasoning'], null, []],
            'vendor/05-invalid' => [['tools', 'reasoning'], ['supported_efforts' => ['high', 'invented']], []],
            'vendor/06-default' => [['tools', 'reasoning'], ['supported_efforts' => ['default', 'high']], []],
            'vendor/07-duplicate' => [['tools', 'reasoning'], ['supported_efforts' => ['high', 'high']], []],
            'vendor/08-bad-mandatory' => [['tools', 'reasoning'], ['supported_efforts' => ['high'], 'mandatory' => 'true'], []],
            'vendor/09-bad-type' => [['tools', 'reasoning'], ['supported_efforts' => ['high', null]], []],
            'vendor/10-missing-mandatory' => [['tools', 'reasoning'], ['supported_efforts' => ['minimal', 'medium', 'xhigh']], ['minimal', 'medium', 'xhigh']],
            'vendor/11-object-efforts' => [['tools', 'reasoning'], ['supported_efforts' => (object) [0 => 'high']], []],
            'vendor/12-object-parameters' => [(object) ['tools', 'reasoning'], ['supported_efforts' => ['high']], []],
        ];
        foreach ($fixtures as $id => [$parameters, $reasoning]) {
            LlmModel::factory()->create(['id' => $id, 'supported_parameters' => $parameters, 'reasoning' => $reasoning]);
        }
        $response = $this->actingAs($user)->getJson('/api/v1/models')->assertOk();
        foreach (array_values($fixtures) as $index => [, , $expected]) {
            $response->assertJsonPath('data.'.$index.'.reasoning_efforts', $expected);
        }
    });

    it('exposes euro model estimates and the selected reasoning partition to a project key', function (): void {
        config()->set('cache.default', 'array');
        Cache::flush();
        $requester = User::factory()->create();
        $project = $this->projectFor($requester);
        [, $token] = $this->projectKey($project, $requester);
        $tenant = $this->billingMedianTenant();
        $model = LlmModel::factory()->create(['id' => 'vendor/cost-estimate']);
        $insufficient = LlmModel::factory()->create(['id' => 'vendor/insufficient']);

        foreach (range(1, 10) as $_) {
            $invocation = $this->billingMedianSample($tenant, $model->getKey(), '0.02', ['currency' => 'EUR']);
            $invocation->update(['metadata' => ['reasoning_effort' => 'low']]);
        }

        $response = $this->withToken($token)->getJson('/api/v1/models');

        $response
            ->assertOk()
            ->assertJsonPath('data.0.id', $model->getKey())
            ->assertJsonPath('data.0.cost_estimate.currency', 'EUR')
            ->assertJsonPath('data.0.cost_estimate.aggregate.status', 'available')
            ->assertJsonPath('data.0.cost_estimate.aggregate.p25', '0.020000000000')
            ->assertJsonPath('data.0.cost_estimate.aggregate.p75', '0.020000000000')
            ->assertJsonPath('data.0.cost_estimate.aggregate.p95', '0.020000000000')
            ->assertJsonPath('data.0.cost_estimate.by_reasoning.low.status', 'available')
            ->assertJsonPath('data.0.cost_estimate.by_reasoning.low.p95', '0.020000000000')
            ->assertJsonMissingPath('data.0.cost_estimate.by_reasoning.default')
            ->assertJsonPath('data.1.id', $insufficient->getKey())
            ->assertJsonPath('data.1.cost_estimate.aggregate.status', 'insufficient_data')
            ->assertJsonMissingPath('data.1.cost_estimate.aggregate.p25');

        expect(json_decode((string) $response->getContent())->data[1]->cost_estimate->by_reasoning)
            ->toBeInstanceOf(stdClass::class);
    });

    it('reports the weighted share of explicit cache reads only for valid measured calls in the project', function (): void {
        $tenant = $this->billingMedianTenant();
        $other = $this->billingMedianTenant();
        [, $token] = $this->projectKey($tenant['project']);
        $model = LlmModel::factory()->create(['id' => 'vendor/cached']);
        $missed = LlmModel::factory()->create(['id' => 'vendor/missed']);
        $unmeasured = LlmModel::factory()->create(['id' => 'vendor/unmeasured']);

        $record = function (array $scope, LlmModel $model, array $usage, array $options = []): void {
            $this->billingMedianInvocation($scope, $model->getKey(), [
                'provider' => $options['provider'] ?? 'openrouter',
                'status' => $options['status'] ?? 'completed',
                'observations' => [],
            ])->update([
                'usage' => $usage,
                'started_at' => $options['started_at'] ?? now()->subHour(),
            ]);
        };

        // Weighted ratio: 80/(100 + 300) = 20%, not the average of request percentages.
        $record($tenant, $model, ['input_tokens' => 100, 'cached_read_tokens' => 80, 'cached_write_tokens' => 20]);
        $record($tenant, $model, ['input_tokens' => 300, 'cached_read_tokens' => 0]);
        $record($tenant, $model, ['input_tokens' => 10_000]);
        $record($tenant, $model, ['input_tokens' => 10_000, 'cached_read_tokens' => null]);
        $record($tenant, $model, ['input_tokens' => 10_000, 'cached_read_tokens' => -1]);
        $record($tenant, $model, ['input_tokens' => 10_000, 'cached_read_tokens' => 10_001]);
        $record($tenant, $model, ['input_tokens' => 10_000, 'cached_read_tokens' => 1.5]);
        $record($tenant, $model, ['input_tokens' => '10000', 'cached_read_tokens' => 0]);
        $record($tenant, $model, ['input_tokens' => 0, 'cached_read_tokens' => 0]);
        $record($tenant, $model, ['input_tokens' => 10_000, 'cached_read_tokens' => 10_000], ['status' => 'failed']);
        $record($tenant, $model, ['input_tokens' => 10_000, 'cached_read_tokens' => 10_000], ['provider' => 'anthropic']);
        $record($tenant, $model, ['input_tokens' => 10_000, 'cached_read_tokens' => 10_000], ['started_at' => now()->subDays(31)]);
        $record($tenant, $model, ['input_tokens' => 10_000, 'cached_read_tokens' => 10_000], ['started_at' => now()->addHour()]);
        $record($other, $model, ['input_tokens' => 10_000, 'cached_read_tokens' => 10_000]);
        $record($tenant, $missed, ['input_tokens' => 350, 'cached_read_tokens' => 0]);
        $record($tenant, $unmeasured, ['input_tokens' => 350, 'cached_write_tokens' => 150]);

        $this->withToken($token)->getJson('/api/v1/models')
            ->assertOk()
            ->assertJsonPath('data.0.id', $model->getKey())
            ->assertJsonPath('data.0.observed_cache_read', [
                'percentage' => 20,
                'measured_calls' => 2,
                'window_days' => 30,
            ])
            ->assertJsonPath('data.1.id', $missed->getKey())
            ->assertJsonPath('data.1.observed_cache_read.percentage', 0)
            ->assertJsonPath('data.2.id', $unmeasured->getKey())
            ->assertJsonMissingPath('data.2.observed_cache_read');
    });

    it('never exposes project cache measurements in the catalog without project context', function (): void {
        $user = User::factory()->create();
        $tenant = $this->billingMedianTenant();
        $model = LlmModel::factory()->create(['id' => 'vendor/cached']);
        $this->billingMedianInvocation($tenant, $model->getKey(), ['observations' => []])->update([
            'usage' => ['input_tokens' => 100, 'cached_read_tokens' => 50],
            'started_at' => now()->subHour(),
        ]);

        $this->actingAs($user)->getJson('/api/v1/models')
            ->assertOk()
            ->assertJsonPath('data.0.id', $model->getKey())
            ->assertJsonMissingPath('data.0.observed_cache_read');
    });

    it('lists project teams with their ids among the catalog entries', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
        ]);
        $team = Team::factory()->create([
            'project_id' => $project->getKey(),
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response = $this->actingAs($user)
            ->withHeader('X-Envai-Project-Id', $project->getKey())
            ->getJson('/api/v1/models');

        $response
            ->assertOk()
            ->assertJsonPath('data.0.id', $team->getKey())
            ->assertJsonPath('data.0.object', 'model')
            ->assertJsonPath('data.0.type', 'team')
            ->assertJsonPath('data.0.owned_by', 'envai')
            ->assertJsonPath('data.0.team_id', $team->getKey())
            ->assertJsonMissingPath('data.0.cost_estimate')
            ->assertJsonPath('data.0.created', $team->created_at->getTimestamp())
            ->assertJsonPath('data.0.deprecated', false)
            ->assertJsonPath('data.0.sunset_at', null);
    });

    it('orders llm entries by id, then teams by created_at and id', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
        ]);
        LlmModel::factory()->create(['id' => 'openai/gpt-5-mini']);
        LlmModel::factory()->create(['id' => 'anthropic/claude-sonnet-4-5']);
        $first = Team::factory()->create([
            'project_id' => $project->getKey(),
            'created_at' => '2026-01-01 00:00:00',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);
        $second = Team::factory()->create([
            'project_id' => $project->getKey(),
            'created_at' => '2026-01-02 00:00:00',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response = $this->actingAs($user)
            ->withHeader('X-Envai-Project-Id', $project->getKey())
            ->getJson('/api/v1/models');

        $response
            ->assertOk()
            ->assertJsonPath('data.0.id', 'anthropic/claude-sonnet-4-5')
            ->assertJsonPath('data.1.id', 'openai/gpt-5-mini')
            ->assertJsonPath('data.2.id', $first->getKey())
            ->assertJsonPath('data.3.id', $second->getKey());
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

    it('never includes teams of other projects', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $other = Project::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $other->getKey(),
        ]);
        Team::factory()->create([
            'project_id' => $other->getKey(),
            'name' => 'Secret team',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response = $this->actingAs($user)
            ->withHeader('X-Envai-Project-Id', $project->getKey())
            ->getJson('/api/v1/models');

        $response
            ->assertOk()
            ->assertJsonCount(0, 'data')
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
                        'selectable',
                        'sunset_at',
                    ],
                ],
                'defaults' => [
                    'orchestrator',
                    'subagent',
                ],
            ]);
    });

    it('returns only the key project teams with a project key', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        Team::factory()->create(['project_id' => $project->getKey(), 'name' => 'Visible team']);
        Team::factory()->create(['project_id' => $otherProject->getKey(), 'name' => 'Hidden team']);
        [, $token] = $this->projectKey($project);

        $response = $this->withToken($token)->getJson('/api/v1/models');

        $response->assertOk()->assertJsonCount(1, 'data');
        expect(collect($response->json('data'))->pluck('team_id')->all())->toBe([$project->teams()->firstOrFail()->getKey()]);
        $response->assertDontSee('Hidden team');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $response = $this->getJson('/api/v1/models');

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });

    it('exposes the openrouter metadata on llm entries', function (): void {
        $user = User::factory()->create();
        $model = LlmModel::factory()->create([
            'id' => 'vendor/model',
            'display_name' => 'Vendor Model',
            'description' => 'Catalog description',
            'canonical_slug' => 'vendor/model-2026',
            'hugging_face_id' => 'vendor/model',
            'context_length' => 128_000,
            'max_completion_tokens' => 4096,
            'pricing' => ['prompt' => '0.000001', 'overrides' => [['prompt' => '0.0000005']]],
            'architecture' => ['input_modalities' => ['text'], 'output_modalities' => ['text']],
            'supported_parameters' => ['temperature', 'top_p'],
            'default_parameters' => ['temperature' => 0.7],
            'reasoning' => ['mandatory' => false],
            'knowledge_cutoff' => '2024-06-30',
            'upstream_expiration_date' => '2026-12-31',
            'alias_target' => ['slug' => 'vendor/model-2026'],
            'is_moderated' => false,
            'last_seen_at' => now(),
            'synced_at' => now(),
        ]);

        $response = $this->actingAs($user)->getJson('/api/v1/models');

        $response
            ->assertOk()
            ->assertJsonPath('data.0.display_name', 'Vendor Model')
            ->assertJsonPath('data.0.description', 'Catalog description')
            ->assertJsonPath('data.0.canonical_slug', 'vendor/model-2026')
            ->assertJsonPath('data.0.hugging_face_id', 'vendor/model')
            ->assertJsonPath('data.0.context_length', 128_000)
            ->assertJsonPath('data.0.max_completion_tokens', 4096)
            ->assertJsonPath('data.0.pricing.prompt', '0.000001')
            ->assertJsonPath('data.0.pricing.overrides.0.prompt', '0.0000005')
            ->assertJsonPath('data.0.architecture.output_modalities', ['text'])
            ->assertJsonPath('data.0.supported_parameters', ['temperature', 'top_p'])
            ->assertJsonPath('data.0.default_parameters.temperature', 0.7)
            ->assertJsonPath('data.0.reasoning.mandatory', false)
            ->assertJsonPath('data.0.knowledge_cutoff', '2024-06-30')
            ->assertJsonPath('data.0.upstream_expiration_date', '2026-12-31')
            ->assertJsonPath('data.0.alias_target.slug', 'vendor/model-2026')
            ->assertJsonPath('data.0.is_moderated', false)
            ->assertJsonPath('data.0.synced_at', $model->fresh()->synced_at->toISOString())
            ->assertJsonMissingPath('data.0.upstream_payload_hash')
            ->assertJsonMissingPath('data.0.last_seen_at')
            ->assertJsonMissingPath('data.0.upstream_available');
    });

    it('excludes decisions only models and unusable defaults from the chat catalog', function (): void {
        $user = User::factory()->create();
        $chatModel = LlmModel::factory()->create(['id' => 'vendor/text']);
        $decisions = LlmModel::factory()->create([
            'id' => 'openai/gpt-6-luna-decisions',
            'architecture' => ['output_modalities' => ['decisions']],
        ]);
        ModelDefault::factory()->create([
            'role' => 'orchestrator',
            'model_id' => $decisions->getKey(),
        ]);
        ModelDefault::factory()->create([
            'role' => 'subagent',
            'model_id' => $chatModel->getKey(),
        ]);

        $response = $this->actingAs($user)->getJson('/api/v1/models');

        $response
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', 'vendor/text')
            ->assertJsonPath('defaults.orchestrator', null)
            ->assertJsonPath('defaults.subagent', 'vendor/text')
            ->assertDontSee('openai/gpt-6-luna-decisions');
    });

    it('retains text defaults when their models are unavailable or past sunset', function (): void {
        $user = User::factory()->create();
        $unavailable = LlmModel::factory()->create([
            'id' => 'vendor/unavailable-default',
            'upstream_available' => false,
        ]);
        $sunset = LlmModel::factory()->removed()->create(['id' => 'vendor/sunset-default']);
        ModelDefault::factory()->create([
            'role' => 'orchestrator',
            'model_id' => $unavailable->getKey(),
        ]);
        ModelDefault::factory()->create([
            'role' => 'subagent',
            'model_id' => $sunset->getKey(),
        ]);

        $response = $this->actingAs($user)->getJson('/api/v1/models');

        $response
            ->assertOk()
            ->assertJsonCount(0, 'data')
            ->assertJsonPath('defaults.orchestrator', 'vendor/unavailable-default')
            ->assertJsonPath('defaults.subagent', 'vendor/sunset-default');
    });

    it('marks only llm entries selectable without filtering or a price gate', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $orchestrator = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);
        Team::factory()->create([
            'project_id' => $project->getKey(),
            'orchestrator_id' => $orchestrator->getKey(),
        ]);
        LlmModel::factory()->create([
            'id' => 'vendor/compatible',
            'provider' => 'vendor',
            'context_length' => 128_000,
            'pricing' => null,
            'architecture' => ['input_modalities' => ['text'], 'output_modalities' => ['text']],
            'supported_parameters' => ['temperature', 'tools'],
        ]);
        LlmModel::factory()->create([
            'id' => 'vendor/incompatible',
            'context_length' => 128_000,
            'architecture' => ['input_modalities' => ['text'], 'output_modalities' => ['text']],
            'supported_parameters' => ['temperature'],
        ]);

        $response = $this->actingAs($user)
            ->withHeader('X-Envai-Project-Id', $project->getKey())
            ->getJson('/api/v1/models');

        $response
            ->assertOk()
            ->assertJsonCount(3, 'data')
            ->assertJsonPath('data.0.id', 'vendor/compatible')
            ->assertJsonPath('data.0.owned_by', 'vendor')
            ->assertJsonPath('data.0.selectable', true)
            ->assertJsonPath('data.0.pricing', null)
            ->assertJsonPath('data.1.id', 'vendor/incompatible')
            ->assertJsonPath('data.1.selectable', false)
            ->assertJsonPath('data.2.type', 'team')
            ->assertJsonMissingPath('data.2.selectable');
    });

    it('excludes models that are unavailable upstream', function (): void {
        $user = User::factory()->create();
        LlmModel::factory()->create([
            'id' => 'vendor/hidden',
            'upstream_available' => false,
        ]);

        $response = $this->actingAs($user)->getJson('/api/v1/models');

        $response
            ->assertOk()
            ->assertJsonCount(0, 'data')
            ->assertDontSee('vendor/hidden');
    });
});
