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
});
