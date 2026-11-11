<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\Project;
use Illuminate\Database\QueryException;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;
use Illuminate\Support\Str;

function generationIdempotencyMigration(): object
{
    return require database_path('migrations/2026_10_20_000005_add_image_generation_idempotency_key.php');
}

function generationIdempotencyColumns(): Collection
{
    return collect(Schema::getColumns('image_generation_requests'))->keyBy('name');
}

function generationIdempotencyIndex(): ?array
{
    return collect(Schema::getIndexes('image_generation_requests'))
        ->firstWhere('name', 'image_generation_idempotency_unique');
}

function generationIdempotencyRow(Project $project, ?string $idempotencyKeyHash): array
{
    $createdAt = now()->startOfSecond();

    $apiKey = ApiKey::factory()->for($project)->create();

    return [
        'id' => 'igr_'.(string) Str::ulid(),
        'project_id' => $project->getKey(),
        'api_key_id' => $apiKey->getKey(),
        'idempotency_key_hash' => $idempotencyKeyHash,
        'created_at' => $createdAt,
        'updated_at' => $createdAt,
        'expires_at' => $createdAt->copy()->addHours(2),
    ];
}

function generationIdempotencyInsert(Project $project, ?string $idempotencyKeyHash): string
{
    $row = generationIdempotencyRow($project, $idempotencyKeyHash);

    DB::table('image_generation_requests')->insert($row);

    return $row['id'];
}

function generationIdempotencyInsertLegacy(Project $project): string
{
    $row = generationIdempotencyRow($project, null);
    unset($row['idempotency_key_hash']);

    DB::table('image_generation_requests')->insert($row);

    return $row['id'];
}

function generationIdempotencyExpectUniqueViolation(callable $callback): void
{
    try {
        DB::transaction(fn () => $callback());
    } catch (QueryException $exception) {
        expect($exception->getCode())->toBe('23505')
            ->and($exception->getMessage())->toContain('image_generation_idempotency_unique');

        return;
    }

    throw new RuntimeException('Expected the project-scoped image generation idempotency index to reject the insert.');
}

describe('image generation idempotency schema', function (): void {
    it('adds a nullable 64 character key hash with a project scoped unique index', function (): void {
        $columns = generationIdempotencyColumns();

        expect($columns->has('idempotency_key_hash'))->toBeTrue()
            ->and($columns['idempotency_key_hash']['type'])->toBe('character varying(64)')
            ->and($columns['idempotency_key_hash']['nullable'])->toBeTrue()
            ->and($columns['idempotency_key_hash']['default'])->toBeNull()
            ->and($columns->keys())->not->toContain('idempotency_key', 'prompt', 'prompt_hash');

        $index = generationIdempotencyIndex();

        expect($index)->not->toBeNull()
            ->and($index['columns'])->toBe(['project_id', 'idempotency_key_hash'])
            ->and($index['unique'])->toBeTrue()
            ->and($index['primary'])->toBeFalse();
    });

    it('rejects a repeated key hash inside the same project', function (): void {
        $project = Project::factory()->create();
        $hash = str_repeat('a', 64);

        generationIdempotencyInsert($project, $hash);
        generationIdempotencyExpectUniqueViolation(fn () => generationIdempotencyInsert($project, $hash));

        expect(DB::table('image_generation_requests')
            ->where('project_id', $project->getKey())
            ->where('idempotency_key_hash', $hash)
            ->count())->toBe(1);
    });

    it('allows the same key hash in another project', function (): void {
        $hash = str_repeat('b', 64);
        $first = Project::factory()->create();
        $second = Project::factory()->create();

        generationIdempotencyInsert($first, $hash);
        generationIdempotencyInsert($second, $hash);

        expect(DB::table('image_generation_requests')->where('idempotency_key_hash', $hash)->count())->toBe(2);
    });

    it('allows repeated requests without an idempotency key', function (): void {
        $project = Project::factory()->create();

        generationIdempotencyInsert($project, null);
        generationIdempotencyInsert($project, null);

        expect(DB::table('image_generation_requests')
            ->where('project_id', $project->getKey())
            ->whereNull('idempotency_key_hash')
            ->count())->toBe(2);
    });

    it('rolls back and reapplies without backfilling or rewriting generation history', function (): void {
        $project = Project::factory()->create();
        $migration = generationIdempotencyMigration();

        $migration->down();

        expect(Schema::hasColumn('image_generation_requests', 'idempotency_key_hash'))->toBeFalse()
            ->and(generationIdempotencyIndex())->toBeNull();

        $legacyId = generationIdempotencyInsertLegacy($project);
        $legacyBefore = DB::table('image_generation_requests')->where('id', $legacyId)->first();

        $migration->up();

        $legacyAfter = DB::table('image_generation_requests')->where('id', $legacyId)->first();
        $hash = str_repeat('c', 64);

        expect($legacyAfter)->not->toBeNull()
            ->and($legacyAfter->idempotency_key_hash)->toBeNull()
            ->and($legacyAfter->created_at)->toBe($legacyBefore->created_at)
            ->and($legacyAfter->expires_at)->toBe($legacyBefore->expires_at)
            ->and(generationIdempotencyIndex()['unique'])->toBeTrue();

        generationIdempotencyInsert($project, $hash);
        generationIdempotencyExpectUniqueViolation(fn () => generationIdempotencyInsert($project, $hash));
    });

    it('releases the key hash when the generation row is deleted', function (): void {
        $project = Project::factory()->create();
        $hash = str_repeat('d', 64);
        $id = generationIdempotencyInsert($project, $hash);

        DB::table('image_generation_requests')->where('id', $id)->delete();

        generationIdempotencyInsert($project, $hash);

        expect(DB::table('image_generation_requests')
            ->where('project_id', $project->getKey())
            ->where('idempotency_key_hash', $hash)
            ->count())->toBe(1);
    });
});
