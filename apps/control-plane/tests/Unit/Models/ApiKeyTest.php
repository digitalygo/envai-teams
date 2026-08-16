<?php

declare(strict_types=1);

use App\Models\ApiKey;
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

    it('does not mass assign user_id', function (): void {
        $user = User::factory()->create();

        $apiKey = new ApiKey([
            'name' => 'Test key',
            'user_id' => $user->getKey(),
        ]);

        expect($apiKey->user_id)->toBeNull();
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
        $user = User::factory()->create();
        $id = ApiKey::prefix().'_'.(string) Str::ulid();

        DB::table('api_keys')->insert([
            'id' => $id,
            'user_id' => $user->getKey(),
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

    it('returns the owner user', function (): void {
        $user = User::factory()->create();
        $apiKey = ApiKey::factory()->create(['user_id' => $user->getKey()]);

        expect($apiKey->owner->getKey())->toBe($user->getKey());
        expect($apiKey->owner)->toBeInstanceOf(User::class);
    });

    it('defines a unique index on id and user_id', function (): void {
        $indexes = collect(Schema::getIndexes('api_keys'))->keyBy('name');

        expect($indexes->has('api_keys_id_user_id_unique'))->toBeTrue();
        expect($indexes->get('api_keys_id_user_id_unique')['unique'])->toBeTrue();
    });

    it('defines the expected columns with jsonb scopes and nullable timestamps', function (): void {
        $columns = collect(Schema::getColumns('api_keys'))->keyBy('name');

        expect($columns->keys()->all())->toBe([
            'id',
            'user_id',
            'name',
            'scopes',
            'token_hash',
            'kid',
            'expires_at',
            'revoked_at',
            'created_at',
            'updated_at',
        ]);
        expect($columns->get('scopes')['type'])->toBe('jsonb');
        expect($columns->get('scopes')['nullable'])->toBeFalse();
        expect($columns->get('expires_at')['type'])->toBe('timestamp(0) with time zone');
        expect($columns->get('expires_at')['nullable'])->toBeTrue();
        expect($columns->get('revoked_at')['type'])->toBe('timestamp(0) with time zone');
        expect($columns->get('revoked_at')['nullable'])->toBeTrue();
    });

    it('defines a foreign key to users with cascade delete', function (): void {
        $foreignKeys = collect(Schema::getForeignKeys('api_keys'))->keyBy('name');

        expect($foreignKeys->has('api_keys_user_id_foreign'))->toBeTrue();
        $foreignKey = $foreignKeys->get('api_keys_user_id_foreign');
        expect($foreignKey['columns'])->toBe(['user_id']);
        expect($foreignKey['foreign_table'])->toBe('users');
        expect($foreignKey['foreign_columns'])->toBe(['id']);
        expect($foreignKey['on_delete'])->toBe('cascade');
    });

    it('defines an index on user_id created_at and id', function (): void {
        $indexes = collect(Schema::getIndexes('api_keys'))->keyBy('name');

        expect($indexes->has('api_keys_user_id_created_at_id_index'))->toBeTrue();
        expect($indexes->get('api_keys_user_id_created_at_id_index')['columns'])->toBe(['user_id', 'created_at', 'id']);
    });

    it('defines an index on revoked_at', function (): void {
        $indexes = collect(Schema::getIndexes('api_keys'))->keyBy('name');

        expect($indexes->has('api_keys_revoked_at_index'))->toBeTrue();
        expect($indexes->get('api_keys_revoked_at_index')['columns'])->toBe(['revoked_at']);
    });

    it('rejects a second row with the same id and user_id', function (): void {
        $apiKey = ApiKey::factory()->create();

        expect(fn () => DB::table('api_keys')->insert([
            'id' => $apiKey->getKey(),
            'user_id' => $apiKey->user_id,
            'name' => 'Duplicate key',
            'token_hash' => str_repeat('b', 64),
            'kid' => 'sig_'.(string) Str::ulid(),
            'created_at' => now(),
            'updated_at' => now(),
        ]))->toThrow(QueryException::class);
    });
});
