<?php

declare(strict_types=1);

use App\Models\LlmModel;
use App\Models\ModelDefault;

describe('ModelDefault', function (): void {
    it('uses role as its string primary key', function (): void {
        $default = new ModelDefault;

        expect($default->getKeyName())->toBe('role');
        expect($default->getIncrementing())->toBeFalse();
        expect($default->getKeyType())->toBe('string');
    });

    it('returns the model it defaults to', function (): void {
        ModelDefault::query()->delete();

        $model = LlmModel::factory()->create();
        $default = ModelDefault::factory()->create([
            'role' => 'orchestrator',
            'model_id' => $model->getKey(),
        ]);

        expect($default->model->getKey())->toBe($model->getKey());
        expect($default->model)->toBeInstanceOf(LlmModel::class);
    });
});
