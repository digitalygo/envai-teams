<?php

declare(strict_types=1);

use App\Models\User;
use App\Models\UserTool;
use App\Models\Workspace;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\Artisan;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;
use Illuminate\Support\Str;

describe('user tools schema', function (): void {
    it('exposes the final user_tools columns without workspace_id', function (): void {
        expect(Schema::hasColumn('user_tools', 'id'))->toBeTrue();
        expect(Schema::hasColumn('user_tools', 'user_id'))->toBeTrue();
        expect(Schema::hasColumn('user_tools', 'name'))->toBeTrue();
        expect(Schema::hasColumn('user_tools', 'kind'))->toBeTrue();
        expect(Schema::hasColumn('user_tools', 'description'))->toBeTrue();
        expect(Schema::hasColumn('user_tools', 'parameters'))->toBeTrue();
        expect(Schema::hasColumn('user_tools', 'timeout_seconds'))->toBeTrue();
        expect(Schema::hasColumn('user_tools', 'workspace_id'))->toBeFalse();
    });

    it('keeps the unique index on user_id and name', function (): void {
        expect(Schema::hasIndex('user_tools', 'user_tools_user_id_name_unique'))->toBeTrue();
    });

    it('uses a 30 character twl_ prefixed string primary key', function (): void {
        $tool = UserTool::factory()->create();

        expect($tool->getKey())->toStartWith('twl_');
        expect(strlen($tool->getKey()))->toBe(30);
        expect(Str::isUlid(substr($tool->getKey(), 4)))->toBeTrue();
    });

    it('applies database defaults for kind, parameters and timeout', function (): void {
        $user = User::factory()->create();

        DB::table('user_tools')->insert([
            'id' => UserTool::prefix().'_'.(string) Str::ulid(),
            'user_id' => $user->getKey(),
            'name' => 'get_weather',
        ]);

        $row = DB::table('user_tools')->where('name', 'get_weather')->first();

        expect($row->kind)->toBe('client');
        expect(json_decode($row->parameters, true))->toBe([]);
        expect($row->timeout_seconds)->toBe(120);
    });

    it('rejects a tool referencing a missing user', function (): void {
        expect(fn () => UserTool::factory()->create([
            'user_id' => 'usr_doesnotexist',
        ]))->toThrow(QueryException::class);
    });

    it('rejects a duplicate tool name for the same user', function (): void {
        $user = User::factory()->create();
        UserTool::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'get_weather',
        ]);

        expect(fn () => UserTool::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'get_weather',
        ]))->toThrow(QueryException::class);
    });

    it('allows the same tool name across different users', function (): void {
        $first = User::factory()->create();
        $second = User::factory()->create();
        UserTool::factory()->create([
            'user_id' => $first->getKey(),
            'name' => 'get_weather',
        ]);

        $tool = UserTool::factory()->create([
            'user_id' => $second->getKey(),
            'name' => 'get_weather',
        ]);

        expect($tool->name)->toBe('get_weather');
        expect(UserTool::query()->where('name', 'get_weather')->count())->toBe(2);
    });

    it('cascades tool deletion when the owner user is deleted', function (): void {
        $user = User::factory()->create();
        $tool = UserTool::factory()->create(['user_id' => $user->getKey()]);

        $user->delete();

        expect(UserTool::query()->find($tool->getKey()))->toBeNull();
    });
});

describe('duplicate (user_id, name) dedupe survivor', function (): void {
    beforeEach(function (): void {
        rescopeRollbackMigration();
    });

    afterEach(function (): void {
        rescopeRollbackMigration();

        DB::table('workspace_tools')->where('name', 'like', 'dedupe_survivor_%')->delete();
        DB::table('workspaces')->where('name', 'like', 'dedupe_survivor_%')->delete();

        rescopeClearMigrationRecord();
    });

    it('keeps the row with the greatest updated_at among duplicate (user_id, name) rows', function (): void {
        $user = User::factory()->create();
        $workspaceOne = insertDedupeSurvivorWorkspace($user, 'dedupe_survivor_ws_1');
        $workspaceTwo = insertDedupeSurvivorWorkspace($user, 'dedupe_survivor_ws_2');
        $workspaceThree = insertDedupeSurvivorWorkspace($user, 'dedupe_survivor_ws_3');

        insertDedupeSurvivorTool($user->getKey(), $workspaceOne, 'dedupe_survivor_tool', now()->subDays(10)->format('Y-m-d H:i:s'), now()->subDays(3)->format('Y-m-d H:i:s'));
        insertDedupeSurvivorTool($user->getKey(), $workspaceTwo, 'dedupe_survivor_tool', now()->subDays(9)->format('Y-m-d H:i:s'), now()->subDays(2)->format('Y-m-d H:i:s'));
        $newest = insertDedupeSurvivorTool($user->getKey(), $workspaceThree, 'dedupe_survivor_tool', now()->subDays(8)->format('Y-m-d H:i:s'), now()->format('Y-m-d H:i:s'));

        rescopeRunMigration();

        $survivors = DB::table('user_tools')
            ->where('user_id', $user->getKey())
            ->where('name', 'dedupe_survivor_tool')
            ->get(['id']);

        expect($survivors)->toHaveCount(1);
        expect($survivors[0]->id)->toBe($newest);
    });

    it('tie-breaks on greater created_at when updated_at is equal', function (): void {
        $user = User::factory()->create();
        $workspaceOne = insertDedupeSurvivorWorkspace($user, 'dedupe_survivor_ws_1');
        $workspaceTwo = insertDedupeSurvivorWorkspace($user, 'dedupe_survivor_ws_2');
        $updatedAt = now()->subDays(2)->format('Y-m-d H:i:s');

        insertDedupeSurvivorTool($user->getKey(), $workspaceOne, 'dedupe_survivor_tool', now()->subDays(10)->format('Y-m-d H:i:s'), $updatedAt);
        $newerCreated = insertDedupeSurvivorTool($user->getKey(), $workspaceTwo, 'dedupe_survivor_tool', now()->subDays(5)->format('Y-m-d H:i:s'), $updatedAt);

        rescopeRunMigration();

        $survivors = DB::table('user_tools')
            ->where('user_id', $user->getKey())
            ->where('name', 'dedupe_survivor_tool')
            ->get(['id']);

        expect($survivors)->toHaveCount(1);
        expect($survivors[0]->id)->toBe($newerCreated);
    });

    it('tie-breaks on greater id when updated_at and created_at are equal', function (): void {
        $user = User::factory()->create();
        $workspaceOne = insertDedupeSurvivorWorkspace($user, 'dedupe_survivor_ws_1');
        $workspaceTwo = insertDedupeSurvivorWorkspace($user, 'dedupe_survivor_ws_2');
        $timestamp = now()->subDays(2)->format('Y-m-d H:i:s');

        $firstId = insertDedupeSurvivorTool($user->getKey(), $workspaceOne, 'dedupe_survivor_tool', $timestamp, $timestamp);
        $secondId = insertDedupeSurvivorTool($user->getKey(), $workspaceTwo, 'dedupe_survivor_tool', $timestamp, $timestamp);

        rescopeRunMigration();

        $survivors = DB::table('user_tools')
            ->where('user_id', $user->getKey())
            ->where('name', 'dedupe_survivor_tool')
            ->get(['id']);

        expect($survivors)->toHaveCount(1);
        expect($survivors[0]->id)->toBe(max($firstId, $secondId));
    });

    it('refuses to migrate when a tool row is not owned by its workspace owner', function (): void {
        $owner = User::factory()->create();
        $intruder = User::factory()->create();
        $workspace = insertDedupeSurvivorWorkspace($owner, 'dedupe_survivor_ws_mismatch');

        insertDedupeSurvivorTool($intruder->getKey(), $workspace, 'dedupe_survivor_tool', now()->subDay()->format('Y-m-d H:i:s'), now()->format('Y-m-d H:i:s'));

        expect(fn () => Artisan::call('migrate', ['--path' => rescopeMigrationFile()]))
            ->toThrow(RuntimeException::class);

        expect(Schema::hasTable('workspace_tools'))->toBeTrue();
        expect(Schema::hasTable('user_tools'))->toBeFalse();
        expect(DB::table('workspace_tools')->where('name', 'dedupe_survivor_tool')->count())->toBe(1);
    });
});

function rescopeMigrationFile(): string
{
    $files = glob(database_path('migrations/*_rescope_workspace_tools_to_user_tools.php'));

    expect($files)->toHaveCount(1);

    return 'database/migrations/'.basename($files[0]);
}

function rescopeClearMigrationRecord(): void
{
    DB::table('migrations')
        ->where('migration', 'like', '%rescope_workspace_tools_to_user_tools')
        ->delete();
}

function rescopeRunMigration(): void
{
    rescopeClearMigrationRecord();
    Artisan::call('migrate', ['--path' => rescopeMigrationFile()]);
}

function rescopeRollbackMigration(): void
{
    Artisan::call('migrate:rollback', ['--path' => rescopeMigrationFile()]);
}

function insertDedupeSurvivorWorkspace(User $user, string $name): string
{
    $id = Workspace::prefix().'_'.(string) Str::ulid();

    DB::table('workspaces')->insert([
        'id' => $id,
        'user_id' => $user->getKey(),
        'name' => $name,
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    return $id;
}

function insertDedupeSurvivorTool(string $userId, string $workspaceId, string $name, string $createdAt, string $updatedAt): string
{
    $id = UserTool::prefix().'_'.(string) Str::ulid();

    DB::table('workspace_tools')->insert([
        'id' => $id,
        'workspace_id' => $workspaceId,
        'user_id' => $userId,
        'name' => $name,
        'kind' => 'client',
        'description' => null,
        'parameters' => '{}',
        'timeout_seconds' => 120,
        'created_at' => $createdAt,
        'updated_at' => $updatedAt,
    ]);

    return $id;
}
