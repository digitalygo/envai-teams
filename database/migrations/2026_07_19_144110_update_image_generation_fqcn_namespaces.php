<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Support\Facades\DB;

return new class extends Migration
{
    private const array TABLES = [
        'image_generation_requests',
        'image_generation_attempts',
    ];

    private const array COLUMNS = [
        'provider_driver',
        'model_driver',
    ];

    private const array PROVIDER_NAMES = [
        'BlackForestLabs',
        'BytePlus',
        'Fal',
        'OpenAI',
        'Recraft',
        'Replicate',
        'Vertex',
    ];

    private const string BACKSLASH = "\x5C";

    private function runUpdate(string $sourceBase, string $targetBase): void
    {
        $sourceLength = strlen($sourceBase);
        $placeholders = implode(', ', array_fill(0, count(self::PROVIDER_NAMES), '?'));

        foreach (self::TABLES as $table) {
            foreach (self::COLUMNS as $column) {
                DB::update(
                    "UPDATE {$table}"
                    ." SET {$column} = ? || SUBSTRING({$column} FROM ? + 1)"
                    ." WHERE LEFT({$column}, ?) = ?"
                    ." AND SPLIT_PART(SUBSTRING({$column} FROM ? + 1), ?, 1) IN ({$placeholders})",
                    [
                        $targetBase,
                        $sourceLength,
                        $sourceLength,
                        $sourceBase,
                        $sourceLength,
                        self::BACKSLASH,
                        ...self::PROVIDER_NAMES,
                    ],
                );
            }
        }
    }

    public function up(): void
    {
        $this->runUpdate(
            sourceBase: "App\Services\AI\\",
            targetBase: "App\Services\AI\Providers\\",
        );
    }

    public function down(): void
    {
        $this->runUpdate(
            sourceBase: "App\Services\AI\Providers\\",
            targetBase: "App\Services\AI\\",
        );
    }
};
