<?php

declare(strict_types=1);

use Database\Seeders\ModelCatalogSeeder;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

function openRouterCatalogMigration(): object
{
    return require database_path('migrations/2026_09_24_000001_add_openrouter_catalog_metadata_to_models_table.php');
}

function openRouterCatalogMetadataColumns(): array
{
    return [
        'canonical_slug',
        'description',
        'context_length',
        'max_completion_tokens',
        'pricing',
        'architecture',
        'supported_parameters',
        'default_parameters',
        'reasoning',
        'knowledge_cutoff',
        'upstream_expiration_date',
        'alias_target',
        'hugging_face_id',
        'is_moderated',
        'upstream_available',
        'last_seen_at',
        'synced_at',
        'upstream_payload_hash',
    ];
}

describe('models openrouter metadata schema', function (): void {
    beforeEach(function (): void {
        $this->seed(ModelCatalogSeeder::class);
    });

    it('adds the openrouter metadata columns', function (): void {
        foreach (openRouterCatalogMetadataColumns() as $column) {
            expect(Schema::hasColumn('models', $column))->toBeTrue();
        }
    });

    it('adds nullable metadata columns and a non null availability default', function (): void {
        $rows = DB::select("select column_name, is_nullable, column_default, data_type from information_schema.columns where table_name = 'models' and column_name in (".implode(', ', array_fill(0, count(openRouterCatalogMetadataColumns()), '?')).') order by column_name', openRouterCatalogMetadataColumns());

        expect($rows)->toHaveCount(count(openRouterCatalogMetadataColumns()));

        foreach ($rows as $row) {
            if ($row->column_name === 'upstream_available') {
                continue;
            }

            expect($row->is_nullable)->toBe('YES', $row->column_name.' must stay nullable');
        }

        $availability = collect($rows)->firstWhere('column_name', 'upstream_available');

        expect($availability->is_nullable)->toBe('NO')
            ->and($availability->column_default)->toBe('true')
            ->and($availability->data_type)->toBe('boolean');

        $jsonColumns = collect($rows)->whereIn('column_name', [
            'pricing',
            'architecture',
            'supported_parameters',
            'default_parameters',
            'reasoning',
            'alias_target',
        ]);

        expect($jsonColumns)->toHaveCount(6);

        foreach ($jsonColumns as $column) {
            expect($column->data_type)->toBe('jsonb');
        }

        expect(collect($rows)->firstWhere('column_name', 'description')->data_type)->toBe('text')
            ->and(collect($rows)->firstWhere('column_name', 'knowledge_cutoff')->data_type)->toBe('date')
            ->and(collect($rows)->firstWhere('column_name', 'upstream_expiration_date')->data_type)->toBe('date')
            ->and(collect($rows)->firstWhere('column_name', 'upstream_payload_hash')->data_type)->toBe('character varying');
    });

    it('stores the sync watermark columns as microsecond timestamptz', function (): void {
        $rows = DB::select("select column_name, data_type, datetime_precision from information_schema.columns where table_name = 'models' and column_name in ('last_seen_at', 'synced_at') order by column_name");

        expect($rows)->toHaveCount(2);

        foreach ($rows as $row) {
            expect($row->data_type)->toBe('timestamp with time zone')
                ->and($row->datetime_precision)->toBe(6);
        }
    });

    it('defaults existing rows to upstream available without changing their lifecycle', function (): void {
        expect(DB::table('models')->where('upstream_available', true)->count())
            ->toBe(DB::table('models')->count());

        $row = DB::table('models')->where('id', 'deepseek/deepseek-v4-pro-0813')->first();

        expect($row)->not->toBeNull()
            ->and($row->sunset_at)->toBeNull()
            ->and($row->deprecated_at)->toBeNull()
            ->and($row->synced_at)->toBeNull()
            ->and($row->last_seen_at)->toBeNull()
            ->and($row->upstream_payload_hash)->toBeNull();
    });

    it('keeps the catalog rows provided by the explicit seeder', function (): void {
        expect(DB::table('models')->count())->toBe(5);
    });

    it('rolls back only the openrouter metadata columns', function (): void {
        $migration = openRouterCatalogMigration();

        $migration->down();

        foreach (openRouterCatalogMetadataColumns() as $column) {
            expect(Schema::hasColumn('models', $column))->toBeFalse();
        }

        foreach (['id', 'provider', 'display_name', 'released_at', 'deprecated_at', 'sunset_at', 'created_at', 'updated_at'] as $column) {
            expect(Schema::hasColumn('models', $column))->toBeTrue();
        }

        expect(DB::table('models')->count())->toBe(5);

        $migration->up();

        foreach (openRouterCatalogMetadataColumns() as $column) {
            expect(Schema::hasColumn('models', $column))->toBeTrue();
        }
    });
});
