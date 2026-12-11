<?php

declare(strict_types=1);

use App\Models\LlmModel;
use App\Models\ModelDefault;
use App\Models\User;
use Database\Seeders\ModelCatalogSeeder;
use Illuminate\Support\Facades\DB;

describe('model catalog seeder', function (): void {
    it('creates the curated catalog and role defaults explicitly', function (): void {
        $this->seed(ModelCatalogSeeder::class);

        expect(DB::table('models')->orderBy('id')->pluck('id')->all())->toBe([
            'deepseek/deepseek-v4-flash-vision-exp',
            'deepseek/deepseek-v4-pro-0813',
            'meta/muse-spark-1.2-contributor',
            'moonshotai/kimi-k3',
            'stealth/ox-alpha',
        ])
            ->and(DB::table('models_defaults')->where('role', 'orchestrator')->value('model_id'))->toBe('deepseek/deepseek-v4-pro-0813')
            ->and(DB::table('models_defaults')->where('role', 'subagent')->value('model_id'))->toBe('deepseek/deepseek-v4-pro-0813')
            ->and(User::query()->count())->toBe(0);
    });

    it('is idempotent and preserves existing catalog and default rows', function (): void {
        $this->seed(ModelCatalogSeeder::class);

        LlmModel::query()->where('id', 'stealth/ox-alpha')->update([
            'provider' => 'operator',
            'display_name' => 'Operator override',
        ]);
        ModelDefault::query()->where('role', 'orchestrator')->update([
            'model_id' => 'stealth/ox-alpha',
        ]);

        $this->seed(ModelCatalogSeeder::class);

        expect(LlmModel::query()->count())->toBe(5)
            ->and(ModelDefault::query()->count())->toBe(2)
            ->and(LlmModel::query()->findOrFail('stealth/ox-alpha')->provider)->toBe('operator')
            ->and(LlmModel::query()->findOrFail('stealth/ox-alpha')->display_name)->toBe('Operator override')
            ->and(ModelDefault::query()->findOrFail('orchestrator')->model_id)->toBe('stealth/ox-alpha');
    });
});
