<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Query\Builder;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\DB;

/**
 * Seeds LLM models missing from the catalog, verified against the OpenRouter
 * catalog on 2026-08-23.
 *
 * Insert-if-missing only: rows already present are never overwritten, and
 * models_defaults is left untouched. An idempotent correction step then
 * repairs provider/display_name on the row that was seeded earlier with
 * metadata copy-pasted from deepseek/deepseek-v4-pro-0813.
 */
return new class extends Migration
{
    /**
     * Verified metadata corrections for rows that pre-date this migration.
     *
     * @var array<string, array{provider: string, display_name: string}>
     */
    private const METADATA_CORRECTIONS = [
        'z-ai/glm-5.3-flash' => [
            'provider' => 'z-ai',
            'display_name' => 'glm-5.3-flash',
        ],
    ];

    public function up(): void
    {
        DB::transaction(function (): void {
            foreach ($this->models() as $model) {
                if (DB::table('models')->where('id', $model['id'])->exists()) {
                    continue;
                }

                DB::table('models')->insert($model);
            }

            $this->repairMetadata();
        });
    }

    public function down(): void
    {
        // Deletes only the three rows this migration originally inserted; the
        // repaired pre-existing rows are left untouched (their wrong values are
        // never restored).
        DB::table('models')->whereIn('id', array_column($this->insertedModels(), 'id'))->delete();
    }

    /**
     * Fixes only provider and display_name, firing only when the current
     * values differ, so the step is idempotent.
     */
    private function repairMetadata(): void
    {
        foreach (self::METADATA_CORRECTIONS as $id => $metadata) {
            DB::table('models')
                ->where('id', $id)
                ->where(function (Builder $query) use ($metadata): void {
                    $query->where('provider', '!=', $metadata['provider'])
                        ->orWhere('display_name', '!=', $metadata['display_name']);
                })
                ->update([
                    'provider' => $metadata['provider'],
                    'display_name' => $metadata['display_name'],
                    'updated_at' => now(),
                ]);
        }
    }

    /**
     * @return list<array{
     *     id: string,
     *     provider: string,
     *     display_name: string,
     *     released_at: string,
     *     deprecated_at: null,
     *     sunset_at: null,
     *     created_at: Carbon,
     *     updated_at: Carbon,
     * }>
     */
    private function models(): array
    {
        return [
            ...$this->insertedModels(),
            [
                'id' => 'z-ai/glm-5.3-flash',
                'provider' => 'z-ai',
                'display_name' => 'glm-5.3-flash',
                'released_at' => '2026-08-20 21:24:55',
                'deprecated_at' => null,
                'sunset_at' => null,
                'created_at' => now(),
                'updated_at' => now(),
            ],
        ];
    }

    /**
     * The three rows this migration originally inserted; down() removes only
     * these ids, never the corrected pre-existing rows.
     *
     * @return list<array{
     *     id: string,
     *     provider: string,
     *     display_name: string,
     *     released_at: string,
     *     deprecated_at: null,
     *     sunset_at: null,
     *     created_at: Carbon,
     *     updated_at: Carbon,
     * }>
     */
    private function insertedModels(): array
    {
        return [
            [
                'id' => 'meta/muse-spark-1.2-contributor',
                'provider' => 'meta',
                'display_name' => 'Muse Spark 1.2 Contributor',
                'released_at' => '2026-08-21 15:41:16',
                'deprecated_at' => null,
                'sunset_at' => null,
                'created_at' => now(),
                'updated_at' => now(),
            ],
            [
                'id' => 'deepseek/deepseek-v4-flash-vision-exp',
                'provider' => 'deepseek',
                'display_name' => 'DeepSeek V4 Flash Vision Exp',
                'released_at' => '2026-08-21 08:46:03',
                'deprecated_at' => null,
                'sunset_at' => null,
                'created_at' => now(),
                'updated_at' => now(),
            ],
            [
                'id' => 'moonshotai/kimi-k3',
                'provider' => 'moonshotai',
                'display_name' => 'Kimi K3',
                'released_at' => '2026-07-16 02:10:58',
                'deprecated_at' => null,
                'sunset_at' => null,
                'created_at' => now(),
                'updated_at' => now(),
            ],
        ];
    }
};
