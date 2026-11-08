<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\Project;
use App\Models\User;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;
use Illuminate\Support\Str;

describe('ApiKey', function (): void {
    it('uses api_keys as table name', function (): void {
        expect((new ApiKey)->getTable())->toBe('api_keys');
    });

    it('uses key_ prefix for its 30 character key', function (): void {
        $apiKey = ApiKey::factory()->create();

        $id = $apiKey->getKey();

        expect($id)->toBeString();
        expect($id)->toStartWith('key_');
        expect($id)->toHaveLength(30);
        expect(Str::isUlid(substr($id, 4)))->toBeTrue();
    });

    it('does not mass assign project_id, created_by_user_id or user_id', function (): void {
        $project = Project::factory()->create();
        $user = User::factory()->create();

        $apiKey = new ApiKey([
            'name' => 'Test key',
            'project_id' => $project->getKey(),
            'created_by_user_id' => $user->getKey(),
            'user_id' => $user->getKey(),
        ]);

        expect($apiKey->project_id)->toBeNull();
        expect($apiKey->created_by_user_id)->toBeNull();
        expect($apiKey->getAttributes())->not->toHaveKey('user_id');
    });

    it('mass assigns fillable attributes', function (): void {
        $apiKey = new ApiKey([
            'name' => 'Test key',
            'scopes' => ['completions:write'],
            'token_hash' => str_repeat('a', 64),
            'kid' => 'sig_'.(string) Str::ulid(),
            'expires_at' => now()->addMonth(),
            'revoked_at' => null,
        ]);

        expect($apiKey->name)->toBe('Test key');
        expect($apiKey->scopes)->toBe(['completions:write']);
        expect($apiKey->token_hash)->toBe(str_repeat('a', 64));
        expect($apiKey->kid)->toStartWith('sig_');
        expect($apiKey->expires_at)->toBeInstanceOf(DateTimeInterface::class);
        expect($apiKey->revoked_at)->toBeNull();
    });

    it('defaults scopes to completions:write on new models', function (): void {
        $apiKey = new ApiKey(['name' => 'Test key']);

        expect($apiKey->scopes)->toBe(['completions:write']);
    });

    it('defaults scopes to completions:write at the database level', function (): void {
        $project = Project::factory()->create();
        $id = ApiKey::prefix().'_'.(string) Str::ulid();

        DB::table('api_keys')->insert([
            'id' => $id,
            'project_id' => $project->getKey(),
            'name' => 'Test key',
            'token_hash' => str_repeat('a', 64),
            'kid' => 'sig_'.(string) Str::ulid(),
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        expect(ApiKey::query()->find($id)->scopes)->toBe(['completions:write']);
    });

    it('casts scopes to array', function (): void {
        $apiKey = ApiKey::factory()->create(['scopes' => ['completions:write', 'models:read']]);

        $fresh = $apiKey->fresh();

        expect($fresh->scopes)->toBe(['completions:write', 'models:read']);
        expect($fresh->scopes)->toBeArray();
    });

    it('casts date columns to datetime', function (): void {
        $apiKey = ApiKey::factory()->create([
            'expires_at' => now()->addMonth(),
            'revoked_at' => now(),
        ]);

        $fresh = $apiKey->fresh();

        expect($fresh->expires_at)->toBeInstanceOf(DateTimeInterface::class);
        expect($fresh->revoked_at)->toBeInstanceOf(DateTimeInterface::class);
    });

    it('hides token_hash from array representation', function (): void {
        $apiKey = ApiKey::factory()->create();

        expect($apiKey->toArray())->not->toHaveKey('token_hash');
        expect($apiKey->toArray())->toHaveKey('name');
    });

    it('returns the project and creator audit', function (): void {
        $project = Project::factory()->create();
        $user = User::factory()->create();
        $apiKey = ApiKey::factory()->create([
            'project_id' => $project->getKey(),
            'created_by_user_id' => $user->getKey(),
        ]);

        expect($apiKey->project->getKey())->toBe($project->getKey());
        expect($apiKey->creator->getKey())->toBe($user->getKey());
        expect($apiKey->creator)->toBeInstanceOf(User::class);
    });

    it('keeps the key valid when the creator is deleted', function (): void {
        $project = Project::factory()->create();
        $user = User::factory()->create();
        $apiKey = ApiKey::factory()->create([
            'project_id' => $project->getKey(),
            'created_by_user_id' => $user->getKey(),
        ]);

        $user->delete();

        expect($apiKey->fresh())->not->toBeNull();
        expect($apiKey->fresh()->created_by_user_id)->toBeNull();
    });

    it('defines a unique index on id and project_id', function (): void {
        $indexes = collect(Schema::getIndexes('api_keys'))->keyBy('name');

        expect($indexes->has('api_keys_id_project_id_unique'))->toBeTrue();
        expect($indexes->get('api_keys_id_project_id_unique')['unique'])->toBeTrue();
    });

    it('defines the expected columns with jsonb scopes and nullable timestamps', function (): void {
        $columns = collect(Schema::getColumns('api_keys'))->keyBy('name');

        expect($columns->keys()->all())->toBe([
            'id',
            'created_by_user_id',
            'name',
            'scopes',
            'token_hash',
            'kid',
            'expires_at',
            'revoked_at',
            'created_at',
            'updated_at',
            'project_id',
        ]);
        expect($columns->get('scopes')['type'])->toBe('jsonb');
        expect($columns->get('scopes')['nullable'])->toBeFalse();
        expect($columns->get('expires_at')['type'])->toBe('timestamp(0) with time zone');
        expect($columns->get('expires_at')['nullable'])->toBeTrue();
        expect($columns->get('revoked_at')['type'])->toBe('timestamp(0) with time zone');
        expect($columns->get('revoked_at')['nullable'])->toBeTrue();
        expect($columns->get('project_id')['nullable'])->toBeFalse();
        expect($columns->get('created_by_user_id')['nullable'])->toBeTrue();
    });

    it('defines a project foreign key with restrict delete and a creator audit key with set null', function (): void {
        $foreignKeys = collect(Schema::getForeignKeys('api_keys'))->keyBy('name');

        $project = $foreignKeys->get('api_keys_project_id_foreign');
        expect($project['columns'])->toBe(['project_id']);
        expect($project['foreign_table'])->toBe('projects');
        expect($project['on_delete'])->toBe('restrict');

        $creator = $foreignKeys->get('api_keys_created_by_user_id_foreign');
        expect($creator['columns'])->toBe(['created_by_user_id']);
        expect($creator['foreign_table'])->toBe('users');
        expect($creator['on_delete'])->toBe('set null');
        expect($foreignKeys->has('api_keys_user_id_foreign'))->toBeFalse();
    });

    it('defines an index on project_id created_at and id', function (): void {
        $indexes = collect(Schema::getIndexes('api_keys'))->keyBy('name');

        expect($indexes->has('api_keys_project_id_created_at_id_index'))->toBeTrue();
        expect($indexes->get('api_keys_project_id_created_at_id_index')['columns'])->toBe(['project_id', 'created_at', 'id']);
    });

    it('defines an index on revoked_at', function (): void {
        $indexes = collect(Schema::getIndexes('api_keys'))->keyBy('name');

        expect($indexes->has('api_keys_revoked_at_index'))->toBeTrue();
        expect($indexes->get('api_keys_revoked_at_index')['columns'])->toBe(['revoked_at']);
    });

    it('rejects a second row with the same id and project_id', function (): void {
        $apiKey = ApiKey::factory()->create();

        expect(fn () => DB::table('api_keys')->insert([
            'id' => $apiKey->getKey(),
            'project_id' => $apiKey->project_id,
            'name' => 'Duplicate key',
            'token_hash' => str_repeat('b', 64),
            'kid' => 'sig_'.(string) Str::ulid(),
            'created_at' => now(),
            'updated_at' => now(),
        ]))->toThrow(QueryException::class);
    });
});
