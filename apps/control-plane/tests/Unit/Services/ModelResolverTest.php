<?php

declare(strict_types=1);

use App\Models\LlmModel;
use App\Models\ModelDefault;
use App\Services\ModelResolver;

describe('ModelResolver', function (): void {
    beforeEach(function (): void {
        ModelDefault::query()->delete();
        LlmModel::query()->delete();
    });

    it('returns the request model when it is available in the catalog', function (): void {
        LlmModel::factory()->create(['id' => 'openai/gpt-5-mini']);

        $resolved = (new ModelResolver)->resolve('orchestrator', 'openai/gpt-5-mini');

        expect($resolved)->toBe('openai/gpt-5-mini');
    });

    it('prefers the request model over the agent model and the role default', function (): void {
        $default = LlmModel::factory()->create(['id' => 'anthropic/claude-sonnet-4-5']);
        LlmModel::factory()->create(['id' => 'openai/gpt-5-mini']);
        LlmModel::factory()->create(['id' => 'anthropic/claude-sonnet-4']);
        ModelDefault::factory()->create([
            'role' => 'orchestrator',
            'model_id' => $default->getKey(),
        ]);

        $resolved = (new ModelResolver)->resolve(
            'orchestrator',
            'openai/gpt-5-mini',
            'anthropic/claude-sonnet-4',
        );

        expect($resolved)->toBe('openai/gpt-5-mini');
    });

    it('falls back to the agent model when the request model is not in the catalog', function (): void {
        LlmModel::factory()->create(['id' => 'openai/gpt-5-mini']);

        $resolved = (new ModelResolver)->resolve('orchestrator', 'unknown/model', 'openai/gpt-5-mini');

        expect($resolved)->toBe('openai/gpt-5-mini');
    });

    it('falls back to the agent model when the request model is past sunset', function (): void {
        LlmModel::factory()->removed()->create(['id' => 'openai/gpt-4o']);
        LlmModel::factory()->create(['id' => 'openai/gpt-5-mini']);

        $resolved = (new ModelResolver)->resolve('orchestrator', 'openai/gpt-4o', 'openai/gpt-5-mini');

        expect($resolved)->toBe('openai/gpt-5-mini');
    });

    it('prefers the agent model over the role default when both candidates are available', function (): void {
        $default = LlmModel::factory()->create(['id' => 'anthropic/claude-sonnet-4-5']);
        LlmModel::factory()->create(['id' => 'openai/gpt-5-mini']);
        ModelDefault::factory()->create([
            'role' => 'orchestrator',
            'model_id' => $default->getKey(),
        ]);

        $resolved = (new ModelResolver)->resolve('orchestrator', null, 'openai/gpt-5-mini');

        expect($resolved)->toBe('openai/gpt-5-mini');
    });

    it('uses the role default when nothing is provided', function (): void {
        $default = LlmModel::factory()->create(['id' => 'anthropic/claude-sonnet-4-5']);
        ModelDefault::factory()->create([
            'role' => 'orchestrator',
            'model_id' => $default->getKey(),
        ]);

        $resolved = (new ModelResolver)->resolve('orchestrator');

        expect($resolved)->toBe('anthropic/claude-sonnet-4-5');
    });

    it('uses the role default when the agent model is past sunset', function (): void {
        $default = LlmModel::factory()->create(['id' => 'anthropic/claude-sonnet-4-5']);
        LlmModel::factory()->removed()->create(['id' => 'openai/gpt-4o']);
        ModelDefault::factory()->create([
            'role' => 'orchestrator',
            'model_id' => $default->getKey(),
        ]);

        $resolved = (new ModelResolver)->resolve('orchestrator', null, 'openai/gpt-4o');

        expect($resolved)->toBe('anthropic/claude-sonnet-4-5');
    });

    it('accepts a deprecated but visible request model', function (): void {
        LlmModel::factory()->deprecated()->create(['id' => 'anthropic/claude-sonnet-4']);

        $resolved = (new ModelResolver)->resolve('orchestrator', 'anthropic/claude-sonnet-4');

        expect($resolved)->toBe('anthropic/claude-sonnet-4');
    });

    it('resolves orchestrator and subagent defaults independently by role', function (): void {
        $orchestratorDefault = LlmModel::factory()->create(['id' => 'anthropic/claude-sonnet-4-5']);
        $subagentDefault = LlmModel::factory()->create(['id' => 'openai/gpt-5-mini']);
        ModelDefault::factory()->create([
            'role' => 'orchestrator',
            'model_id' => $orchestratorDefault->getKey(),
        ]);
        ModelDefault::factory()->create([
            'role' => 'subagent',
            'model_id' => $subagentDefault->getKey(),
        ]);

        $resolver = new ModelResolver;

        expect($resolver->resolve('orchestrator'))->toBe('anthropic/claude-sonnet-4-5');
        expect($resolver->resolve('subagent'))->toBe('openai/gpt-5-mini');
    });

    it('returns the default model id as-is when the default model is past sunset', function (): void {
        LlmModel::factory()->removed()->create(['id' => 'openai/gpt-4o']);
        ModelDefault::factory()->create([
            'role' => 'orchestrator',
            'model_id' => 'openai/gpt-4o',
        ]);

        $resolved = (new ModelResolver)->resolve('orchestrator');

        expect($resolved)->toBe('openai/gpt-4o');
    });

    it('returns an empty string when the role default row is missing', function (): void {
        $resolved = (new ModelResolver)->resolve('orchestrator');

        expect($resolved)->toBe('');
    });

    it('does not treat a request model that is not in the catalog as available', function (): void {
        $default = LlmModel::factory()->create(['id' => 'anthropic/claude-sonnet-4-5']);
        ModelDefault::factory()->create([
            'role' => 'orchestrator',
            'model_id' => $default->getKey(),
        ]);

        $resolved = (new ModelResolver)->resolve('orchestrator', 'unknown/model');

        expect($resolved)->toBe('anthropic/claude-sonnet-4-5');
    });

    it('does not treat an upstream unavailable request model as available', function (): void {
        $default = LlmModel::factory()->create(['id' => 'anthropic/claude-sonnet-4-5']);
        LlmModel::factory()->create(['id' => 'openai/gpt-5-mini', 'upstream_available' => false]);
        ModelDefault::factory()->create([
            'role' => 'orchestrator',
            'model_id' => $default->getKey(),
        ]);

        $resolved = (new ModelResolver)->resolve('orchestrator', 'openai/gpt-5-mini');

        expect($resolved)->toBe('anthropic/claude-sonnet-4-5');
    });

    it('returns the default model id as-is when the default model is unavailable upstream', function (): void {
        LlmModel::factory()->create(['id' => 'openai/gpt-4o', 'upstream_available' => false]);
        ModelDefault::factory()->create([
            'role' => 'orchestrator',
            'model_id' => 'openai/gpt-4o',
        ]);

        $resolved = (new ModelResolver)->resolve('orchestrator');

        expect($resolved)->toBe('openai/gpt-4o');
    });

    it('returns the default model when request and agent models are unavailable upstream', function (): void {
        $default = LlmModel::factory()->create(['id' => 'anthropic/claude-sonnet-4-5']);
        LlmModel::factory()->create(['id' => 'openai/request-model', 'upstream_available' => false]);
        LlmModel::factory()->create(['id' => 'openai/agent-model', 'upstream_available' => false]);
        ModelDefault::factory()->create([
            'role' => 'orchestrator',
            'model_id' => $default->getKey(),
        ]);

        $resolved = (new ModelResolver)->resolve('orchestrator', 'openai/request-model', 'openai/agent-model');

        expect($resolved)->toBe('anthropic/claude-sonnet-4-5');
    });

    it('rejects a decisions only request model and falls back to the agent model', function (): void {
        LlmModel::factory()->create([
            'id' => 'openai/gpt-6-luna-decisions',
            'architecture' => ['output_modalities' => ['decisions']],
        ]);
        LlmModel::factory()->create(['id' => 'openai/gpt-5-mini']);

        $resolved = (new ModelResolver)->resolve(
            'orchestrator',
            'openai/gpt-6-luna-decisions',
            'openai/gpt-5-mini',
        );

        expect($resolved)->toBe('openai/gpt-5-mini');
    });

    it('rejects a decisions only agent model and falls back to the default', function (): void {
        $default = LlmModel::factory()->create(['id' => 'anthropic/claude-sonnet-4-5']);
        LlmModel::factory()->create([
            'id' => 'openai/gpt-6-luna-decisions',
            'architecture' => ['output_modalities' => ['decisions']],
        ]);
        ModelDefault::factory()->create([
            'role' => 'orchestrator',
            'model_id' => $default->getKey(),
        ]);

        $resolved = (new ModelResolver)->resolve('orchestrator', null, 'openai/gpt-6-luna-decisions');

        expect($resolved)->toBe('anthropic/claude-sonnet-4-5');
    });

    it('returns an empty string when the default model is decisions only', function (): void {
        LlmModel::factory()->create([
            'id' => 'openai/gpt-6-luna-decisions',
            'architecture' => ['output_modalities' => ['decisions']],
        ]);
        ModelDefault::factory()->create([
            'role' => 'orchestrator',
            'model_id' => 'openai/gpt-6-luna-decisions',
        ]);

        $resolved = (new ModelResolver)->resolve('orchestrator');

        expect($resolved)->toBe('');
    });
});
