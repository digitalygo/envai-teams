<?php

declare(strict_types=1);

namespace Database\Seeders;

use App\Models\LlmModel;
use App\Models\ModelDefault;
use Illuminate\Database\Seeder;

final class ModelCatalogSeeder extends Seeder
{
    public function run(): void
    {
        foreach ($this->models() as $model) {
            LlmModel::query()->firstOrCreate(
                ['id' => $model['id']],
                $model,
            );
        }

        foreach ($this->defaults() as $role => $modelId) {
            ModelDefault::query()->firstOrCreate(
                ['role' => $role],
                ['model_id' => $modelId],
            );
        }
    }

    private function models(): array
    {
        return [
            [
                'id' => 'deepseek/deepseek-v4-pro-0813',
                'provider' => 'deepseek',
                'display_name' => 'Deepseek v4 Pro 0813',
                'released_at' => '2026-08-13 00:00:00',
            ],
            [
                'id' => 'meta/muse-spark-1.2-contributor',
                'provider' => 'meta',
                'display_name' => 'Muse Spark 1.2 Contributor',
                'released_at' => '2026-08-21 15:41:16',
            ],
            [
                'id' => 'deepseek/deepseek-v4-flash-vision-exp',
                'provider' => 'deepseek',
                'display_name' => 'DeepSeek V4 Flash Vision Exp',
                'released_at' => '2026-08-21 08:46:03',
            ],
            [
                'id' => 'moonshotai/kimi-k3',
                'provider' => 'moonshotai',
                'display_name' => 'Kimi K3',
                'released_at' => '2026-07-16 02:10:58',
            ],
            [
                'id' => 'stealth/ox-alpha',
                'provider' => 'stealth',
                'display_name' => 'Ox Alpha',
                'released_at' => '2026-08-20 21:24:55',
            ],
        ];
    }

    private function defaults(): array
    {
        return [
            'orchestrator' => 'deepseek/deepseek-v4-pro-0813',
            'subagent' => 'deepseek/deepseek-v4-pro-0813',
        ];
    }
}
