<?php

declare(strict_types=1);

use App\Models\LlmModel;
use Database\Seeders\ModelCatalogSeeder;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;

describe('models catalog schema', function (): void {
    beforeEach(function (): void {
        $this->seed(ModelCatalogSeeder::class);
    });

    it('provides the curated model catalog across lifecycle states', function (): void {
        $ids = DB::table('models')->orderBy('id')->pluck('id')->all();

        expect($ids)->toBe([
            'deepseek/deepseek-v4-flash-vision-exp',
            'deepseek/deepseek-v4-pro-0813',
            'meta/muse-spark-1.2-contributor',
            'moonshotai/kimi-k3',
            'stealth/ox-alpha',
        ]);
    });

    it('provides role defaults pointing at available models', function (): void {
        expect(DB::table('models_defaults')->where('role', 'orchestrator')->value('model_id'))
            ->toBe('deepseek/deepseek-v4-pro-0813');
        expect(DB::table('models_defaults')->where('role', 'subagent')->value('model_id'))
            ->toBe('deepseek/deepseek-v4-pro-0813');
    });

    it('rejects a default referencing a missing model', function (): void {
        expect(fn () => DB::table('models_defaults')->insert([
            'role' => 'editor',
            'model_id' => 'nope/does-not-exist',
        ]))->toThrow(QueryException::class);
    });

    it('rejects a duplicate default role', function (): void {
        expect(fn () => DB::table('models_defaults')->insert([
            'role' => 'orchestrator',
            'model_id' => 'openai/gpt-5-mini',
        ]))->toThrow(QueryException::class);
    });

    it('restricts deletion of a model referenced by a default', function (): void {
        expect(fn () => LlmModel::query()->where('id', 'deepseek/deepseek-v4-pro-0813')->delete())
            ->toThrow(QueryException::class);
    });

    it('allows deletion of a model not referenced by a default', function (): void {
        LlmModel::query()->where('id', 'stealth/ox-alpha')->delete();

        expect(DB::table('models')->where('id', 'stealth/ox-alpha')->exists())->toBeFalse();
    });
});
