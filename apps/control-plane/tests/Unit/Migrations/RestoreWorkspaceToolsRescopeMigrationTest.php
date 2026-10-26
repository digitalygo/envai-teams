<?php

declare(strict_types=1);

use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

function rescopeHistoricalConnection(): string
{
    return 'pgsql_historical';
}

function rescopeHistoricalRun(string $migration): void
{
    $previous = DB::getDefaultConnection();
    DB::setDefaultConnection(rescopeHistoricalConnection());

    try {
        (require database_path('migrations/'.$migration))->up();
    } finally {
        DB::setDefaultConnection($previous);
    }
}

function rescopeHistoricalId(string $prefix): string
{
    return $prefix.strtolower((string) Str::ulid());
}

function rescopeHistoricalUser($connection, string $id): void
{
    $connection->table('users')->insert([
        'id' => $id,
        'name' => 'Rescope user',
        'email' => $id.'@example.test',
        'password' => 'password',
        'created_at' => now(),
        'updated_at' => now(),
    ]);
}

function rescopeHistoricalWorkspace($connection, string $id, string $userId, string $name): void
{
    $connection->table('workspaces')->insert([
        'id' => $id,
        'user_id' => $userId,
        'name' => $name,
        'metadata' => '{}',
        'created_at' => now(),
        'updated_at' => now(),
    ]);
}

function rescopeHistoricalTool(
    $connection,
    string $id,
    string $workspaceId,
    string $userId,
    string $name,
    DateTimeInterface|string $createdAt,
    DateTimeInterface|string $updatedAt,
): void {
    $connection->table('workspace_tools')->insert([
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
}

describe('workspace tools rescope migration history', function (): void {
    beforeEach(function (): void {
        $this->schema = 'rescope_hist_'.strtolower((string) Str::ulid());
        config([
            'database.connections.pgsql_historical' => array_merge(
                config('database.connections.pgsql'),
                ['search_path' => 'public'],
            ),
        ]);
        DB::purge(rescopeHistoricalConnection());
        $this->historical = DB::connection(rescopeHistoricalConnection());
        $this->historical->statement('CREATE SCHEMA "'.$this->schema.'"');
        $this->historical->statement('SET search_path TO "'.$this->schema.'"');
        DB::setDefaultConnection(rescopeHistoricalConnection());

        try {
            foreach ([
                '0001_01_01_000000_create_users_table.php',
                '2026_08_10_000001_create_workspaces_table.php',
                '2026_08_25_000001_create_workspace_tools_table.php',
            ] as $migration) {
                (require database_path('migrations/'.$migration))->up();
            }
        } finally {
            DB::setDefaultConnection('pgsql');
        }
    });

    afterEach(function (): void {
        if (isset($this->historical) && $this->historical->transactionLevel() > 0) {
            $this->historical->rollBack();
        }

        if (isset($this->schema)) {
            $this->historical->statement('DROP SCHEMA IF EXISTS "'.$this->schema.'" CASCADE');
        }

        DB::purge(rescopeHistoricalConnection());
        DB::setDefaultConnection('pgsql');
    });

    it('keeps the row with the greatest updated_at among duplicate user and name rows', function (): void {
        $user = rescopeHistoricalId('usr_');
        rescopeHistoricalUser($this->historical, $user);
        $workspaceOne = rescopeHistoricalId('wsp_');
        $workspaceTwo = rescopeHistoricalId('wsp_');
        $workspaceThree = rescopeHistoricalId('wsp_');
        rescopeHistoricalWorkspace($this->historical, $workspaceOne, $user, 'one');
        rescopeHistoricalWorkspace($this->historical, $workspaceTwo, $user, 'two');
        rescopeHistoricalWorkspace($this->historical, $workspaceThree, $user, 'three');
        $old = rescopeHistoricalId('twl_');
        $middle = rescopeHistoricalId('twl_');
        $newest = rescopeHistoricalId('twl_');
        rescopeHistoricalTool($this->historical, $old, $workspaceOne, $user, 'duplicate_tool', now()->subDays(10), now()->subDays(3));
        rescopeHistoricalTool($this->historical, $middle, $workspaceTwo, $user, 'duplicate_tool', now()->subDays(9), now()->subDays(2));
        rescopeHistoricalTool($this->historical, $newest, $workspaceThree, $user, 'duplicate_tool', now()->subDays(8), now());

        $this->historical->beginTransaction();
        rescopeHistoricalRun('2026_08_27_000001_rescope_workspace_tools_to_user_tools.php');

        $survivors = $this->historical->table('user_tools')->where('user_id', $user)->where('name', 'duplicate_tool')->get(['id']);

        $this->historical->rollBack();

        expect($survivors)->toHaveCount(1)
            ->and($survivors[0]->id)->toBe($newest);
    });

    it('tie-breaks on greater created_at when updated_at is equal', function (): void {
        $user = rescopeHistoricalId('usr_');
        rescopeHistoricalUser($this->historical, $user);
        $workspaceOne = rescopeHistoricalId('wsp_');
        $workspaceTwo = rescopeHistoricalId('wsp_');
        rescopeHistoricalWorkspace($this->historical, $workspaceOne, $user, 'one');
        rescopeHistoricalWorkspace($this->historical, $workspaceTwo, $user, 'two');
        $updatedAt = now()->subDays(2);
        $older = rescopeHistoricalId('twl_');
        $newer = rescopeHistoricalId('twl_');
        rescopeHistoricalTool($this->historical, $older, $workspaceOne, $user, 'duplicate_tool', now()->subDays(10), $updatedAt);
        rescopeHistoricalTool($this->historical, $newer, $workspaceTwo, $user, 'duplicate_tool', now()->subDays(5), $updatedAt);

        $this->historical->beginTransaction();
        rescopeHistoricalRun('2026_08_27_000001_rescope_workspace_tools_to_user_tools.php');

        $survivors = $this->historical->table('user_tools')->where('user_id', $user)->where('name', 'duplicate_tool')->get(['id']);

        $this->historical->rollBack();

        expect($survivors)->toHaveCount(1)
            ->and($survivors[0]->id)->toBe($newer);
    });

    it('tie-breaks on greater id when updated_at and created_at are equal', function (): void {
        $user = rescopeHistoricalId('usr_');
        rescopeHistoricalUser($this->historical, $user);
        $workspaceOne = rescopeHistoricalId('wsp_');
        $workspaceTwo = rescopeHistoricalId('wsp_');
        rescopeHistoricalWorkspace($this->historical, $workspaceOne, $user, 'one');
        rescopeHistoricalWorkspace($this->historical, $workspaceTwo, $user, 'two');
        $timestamp = now()->subDays(2);
        $first = 'twl_01ARZ3NDEKTSV4RRFFQ69G5FAV';
        $second = 'twl_01BRZ3NDEKTSV4RRFFQ69G5FAV';
        rescopeHistoricalTool($this->historical, $first, $workspaceOne, $user, 'duplicate_tool', $timestamp, $timestamp);
        rescopeHistoricalTool($this->historical, $second, $workspaceTwo, $user, 'duplicate_tool', $timestamp, $timestamp);

        $this->historical->beginTransaction();
        rescopeHistoricalRun('2026_08_27_000001_rescope_workspace_tools_to_user_tools.php');

        $survivors = $this->historical->table('user_tools')->where('user_id', $user)->where('name', 'duplicate_tool')->get(['id']);

        $this->historical->rollBack();

        expect($survivors)->toHaveCount(1)
            ->and($survivors[0]->id)->toBe($second);
    });

    it('refuses to migrate when a tool row is not owned by its workspace owner', function (): void {
        $owner = rescopeHistoricalId('usr_');
        $intruder = rescopeHistoricalId('usr_');
        rescopeHistoricalUser($this->historical, $owner);
        rescopeHistoricalUser($this->historical, $intruder);
        $workspace = rescopeHistoricalId('wsp_');
        rescopeHistoricalWorkspace($this->historical, $workspace, $owner, 'mismatch');
        rescopeHistoricalTool($this->historical, rescopeHistoricalId('twl_'), $workspace, $intruder, 'duplicate_tool', now()->subDay(), now());

        $this->historical->beginTransaction();
        $threw = false;

        try {
            rescopeHistoricalRun('2026_08_27_000001_rescope_workspace_tools_to_user_tools.php');
        } catch (RuntimeException) {
            $threw = true;
        } finally {
            $this->historical->rollBack();
        }

        expect($threw)->toBeTrue()
            ->and($this->historical->getSchemaBuilder()->hasTable('workspace_tools'))->toBeTrue()
            ->and($this->historical->getSchemaBuilder()->hasTable('user_tools'))->toBeFalse()
            ->and($this->historical->table('workspace_tools')->where('name', 'duplicate_tool')->count())->toBe(1);
    });
});
