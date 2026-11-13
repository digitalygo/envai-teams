<?php

declare(strict_types=1);

use App\Models\LlmModel;
use App\Models\ModelDefault;

describe('LlmModel', function (): void {
    it('uses an explicit string id without auto increment', function (): void {
        $model = new LlmModel;

        expect($model->getIncrementing())->toBeFalse();
        expect($model->getKeyType())->toBe('string');
    });

    it('is available when sunset is null', function (): void {
        $model = LlmModel::factory()->create();

        expect($model->isAvailable())->toBeTrue();
    });

    it('is available when sunset is in the future', function (): void {
        $model = LlmModel::factory()->create(['sunset_at' => now()->addYear()]);

        expect($model->isAvailable())->toBeTrue();
    });

    it('is not available after sunset', function (): void {
        $model = LlmModel::factory()->removed()->create();

        expect($model->isAvailable())->toBeFalse();
    });

    it('is not available when the model is unavailable upstream', function (): void {
        $model = LlmModel::factory()->create(['upstream_available' => false]);

        expect($model->isAvailable())->toBeFalse();
    });

    it('is not available when the model is unavailable upstream with a future sunset', function (): void {
        $model = LlmModel::factory()->create([
            'upstream_available' => false,
            'sunset_at' => now()->addYear(),
        ]);

        expect($model->isAvailable())->toBeFalse();
    });

    it('scopes availability to upstream available models before sunset', function (): void {
        ModelDefault::query()->delete();
        LlmModel::query()->delete();

        LlmModel::factory()->create(['id' => 'vendor/available']);
        LlmModel::factory()->create(['id' => 'vendor/future', 'sunset_at' => now()->addDay()]);
        LlmModel::factory()->create(['id' => 'vendor/unavailable', 'upstream_available' => false]);
        LlmModel::factory()->removed()->create(['id' => 'vendor/past']);

        $ids = LlmModel::query()->upstreamAvailable()->orderBy('id')->pluck('id')->all();

        expect($ids)->toBe(['vendor/available', 'vendor/future']);
    });

    it('treats legacy rows without architecture as chat capable', function (): void {
        $model = LlmModel::factory()->create(['architecture' => null]);

        expect($model->isChatCapable())->toBeTrue()
            ->and($model->isChatAvailable())->toBeTrue();
    });

    it('derives chat capability from the text output modality', function (array $architecture, bool $expected): void {
        $model = LlmModel::factory()->create(['architecture' => $architecture]);

        expect($model->isChatCapable())->toBe($expected)
            ->and($model->isChatAvailable())->toBe($expected);
    })->with([
        'text output' => [['output_modalities' => ['text']], true],
        'text and image output' => [['output_modalities' => ['text', 'image']], true],
        'architecture without output modalities' => [['input_modalities' => ['text']], true],
        'decisions output' => [['output_modalities' => ['decisions']], false],
        'image output' => [['output_modalities' => ['image']], false],
        'audio output' => [['output_modalities' => ['audio']], false],
        'malformed output modalities' => [['output_modalities' => 'text'], false],
    ]);

    it('scopes chat availability to text output without changing purpose general availability', function (): void {
        ModelDefault::query()->delete();
        LlmModel::query()->delete();

        LlmModel::factory()->create(['id' => 'vendor/text']);
        LlmModel::factory()->create([
            'id' => 'vendor/decisions',
            'architecture' => ['output_modalities' => ['decisions']],
        ]);
        LlmModel::factory()->create([
            'id' => 'vendor/image',
            'architecture' => ['output_modalities' => ['image']],
        ]);
        LlmModel::factory()->removed()->create([
            'id' => 'vendor/sunset',
            'architecture' => ['output_modalities' => ['text']],
        ]);
        LlmModel::factory()->create([
            'id' => 'vendor/offline',
            'architecture' => ['output_modalities' => ['text']],
            'upstream_available' => false,
        ]);

        $ids = LlmModel::query()->chatAvailable()->orderBy('id')->pluck('id')->all();

        expect($ids)->toBe(['vendor/text'])
            ->and(LlmModel::query()->findOrFail('vendor/decisions')->isAvailable())->toBeTrue()
            ->and(LlmModel::query()->findOrFail('vendor/image')->isAvailable())->toBeTrue();
    });

    it('casts the openrouter metadata columns', function (): void {
        $model = LlmModel::factory()->create([
            'description' => 'Catalog description',
            'context_length' => 128_000,
            'pricing' => ['prompt' => '0.000001'],
            'architecture' => ['output_modalities' => ['text']],
            'supported_parameters' => ['temperature'],
            'default_parameters' => ['temperature' => 0.7],
            'reasoning' => ['mandatory' => false],
            'alias_target' => ['slug' => 'vendor/model'],
            'is_moderated' => false,
            'knowledge_cutoff' => '2024-06-30',
            'upstream_expiration_date' => '2026-12-31',
            'last_seen_at' => now(),
            'synced_at' => now(),
        ]);

        $fresh = $model->fresh();

        expect($fresh->description)->toBe('Catalog description')
            ->and($fresh->context_length)->toBe(128_000)
            ->and($fresh->pricing)->toBe(['prompt' => '0.000001'])
            ->and($fresh->architecture)->toBe(['output_modalities' => ['text']])
            ->and($fresh->supported_parameters)->toBe(['temperature'])
            ->and($fresh->default_parameters)->toBe(['temperature' => 0.7])
            ->and($fresh->reasoning)->toBe(['mandatory' => false])
            ->and($fresh->alias_target)->toBe(['slug' => 'vendor/model'])
            ->and($fresh->is_moderated)->toBeFalse()
            ->and($fresh->knowledge_cutoff)->toBeInstanceOf(DateTimeInterface::class)
            ->and($fresh->knowledge_cutoff->toDateString())->toBe('2024-06-30')
            ->and($fresh->upstream_expiration_date->toDateString())->toBe('2026-12-31')
            ->and($fresh->last_seen_at)->toBeInstanceOf(DateTimeInterface::class)
            ->and($fresh->synced_at)->toBeInstanceOf(DateTimeInterface::class)
            ->and($fresh->upstream_available)->toBeTrue();
    });

    it('is not deprecated when deprecated_at is null', function (): void {
        $model = LlmModel::factory()->create();

        expect($model->isDeprecated())->toBeFalse();
    });

    it('is not deprecated before deprecated_at', function (): void {
        $model = LlmModel::factory()->create(['deprecated_at' => now()->addMonth()]);

        expect($model->isDeprecated())->toBeFalse();
    });

    it('is deprecated when deprecated_at is past and sunset is future', function (): void {
        $model = LlmModel::factory()->deprecated()->create();

        expect($model->isDeprecated())->toBeTrue();
        expect($model->isAvailable())->toBeTrue();
    });

    it('is deprecated when deprecated_at is past and sunset is null', function (): void {
        $model = LlmModel::factory()->create([
            'deprecated_at' => now()->subMonth(),
            'sunset_at' => null,
        ]);

        expect($model->isDeprecated())->toBeTrue();
        expect($model->isAvailable())->toBeTrue();
    });

    it('is not deprecated after sunset', function (): void {
        $model = LlmModel::factory()->removed()->create();

        expect($model->isDeprecated())->toBeFalse();
    });

    it('casts date columns to datetime', function (): void {
        $model = LlmModel::factory()->deprecated()->create();

        $fresh = $model->fresh();

        expect($fresh->released_at)->toBeInstanceOf(DateTimeInterface::class);
        expect($fresh->deprecated_at)->toBeInstanceOf(DateTimeInterface::class);
        expect($fresh->sunset_at)->toBeInstanceOf(DateTimeInterface::class);
    });

    it('returns the defaults that reference it', function (): void {
        ModelDefault::query()->delete();

        $model = LlmModel::factory()->create();
        ModelDefault::factory()->create([
            'role' => 'orchestrator',
            'model_id' => $model->getKey(),
        ]);

        expect($model->defaults)->toHaveCount(1);
        expect($model->defaults->first())->toBeInstanceOf(ModelDefault::class);
    });

    it('is selectable with known base text tools context and no price', function (): void {
        $model = LlmModel::factory()->deprecated()->create([
            'context_length' => 128_000,
            'pricing' => null,
            'architecture' => ['input_modalities' => ['text'], 'output_modalities' => ['text']],
            'supported_parameters' => ['temperature', 'tools'],
        ]);

        expect($model->isAvailable())->toBeTrue()
            ->and($model->isDeprecated())->toBeTrue()
            ->and($model->isSelectable())->toBeTrue();
    });

    it('is not selectable when runtime or base capabilities are missing', function (array $overrides): void {
        $model = LlmModel::factory()->create(array_merge([
            'context_length' => 128_000,
            'architecture' => ['input_modalities' => ['text'], 'output_modalities' => ['text']],
            'supported_parameters' => ['temperature', 'tools'],
        ], $overrides));

        expect($model->isSelectable())->toBeFalse();
    })->with([
        'upstream unavailable' => [['upstream_available' => false]],
        'past sunset' => [['sunset_at' => now()->subDay()]],
        'missing context' => [['context_length' => null]],
        'zero context' => [['context_length' => 0]],
        'missing architecture' => [['architecture' => null]],
        'missing input modalities' => [['architecture' => ['output_modalities' => ['text']]]],
        'missing text output' => [['architecture' => ['input_modalities' => ['text'], 'output_modalities' => ['image']]]],
        'missing text input' => [['architecture' => ['input_modalities' => ['image'], 'output_modalities' => ['text']]]],
        'missing parameters' => [['supported_parameters' => null]],
        'missing tools' => [['supported_parameters' => ['temperature']]],
    ]);
});
