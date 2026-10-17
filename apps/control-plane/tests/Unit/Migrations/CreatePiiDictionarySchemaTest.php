<?php

declare(strict_types=1);

use App\Models\Chat;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

function expectPiiSchemaFailure(callable $callback): void
{
    try {
        DB::transaction($callback);
    } catch (QueryException) {
        return;
    }

    throw new RuntimeException('Expected the database to reject the operation.');
}

function insertPiiSchemaJournal(Chat $chat, string $turnId): void
{
    DB::table('execution_turn_journal')->insert([
        'turn_id' => $turnId,
        'chat_id' => $chat->getKey(),
        'user_id' => $chat->user_id,
        'workspace_id' => $chat->workspace_id,
        'team_id' => $chat->team_id,
        'status' => 'completed',
        'started_at' => now(),
        'created_at' => now(),
        'updated_at' => now(),
    ]);
}

function insertPiiSchemaScope(Chat $chat, array $overrides = []): void
{
    DB::table('pii_dictionary_scopes')->insert([
        'chat_id' => $chat->getKey(),
        'user_id' => $chat->user_id,
        'workspace_id' => $chat->workspace_id,
        'revision' => 0,
        'envelope' => 'ciphertext',
        'expires_at' => now()->addDay(),
        'created_at' => now(),
        'updated_at' => now(),
        ...$overrides,
    ]);
}

function insertPiiSchemaTurn(Chat $chat, string $turnId, array $overrides = []): void
{
    DB::table('pii_dictionary_turns')->insert([
        'turn_id' => $turnId,
        'chat_id' => $chat->getKey(),
        'user_id' => $chat->user_id,
        'workspace_id' => $chat->workspace_id,
        'claim_token' => 'claim-token',
        'claim_fence' => 0,
        'revision' => 0,
        'envelope' => 'ciphertext',
        'expires_at' => now()->addDay(),
        'created_at' => now(),
        'updated_at' => now(),
        ...$overrides,
    ]);
}

describe('pii dictionary schema', function (): void {
    it('creates both tables with the shared fixed columns and expiry indexes', function (): void {
        expect(Schema::hasTable('pii_dictionary_scopes'))->toBeTrue()
            ->and(Schema::hasTable('pii_dictionary_turns'))->toBeTrue();

        expect(Schema::getColumnListing('pii_dictionary_scopes'))->toBe([
            'chat_id',
            'user_id',
            'workspace_id',
            'revision',
            'envelope',
            'expires_at',
            'created_at',
            'updated_at',
        ]);
        expect(Schema::getColumnListing('pii_dictionary_turns'))->toBe([
            'turn_id',
            'chat_id',
            'user_id',
            'workspace_id',
            'claim_token',
            'claim_fence',
            'revision',
            'envelope',
            'expires_at',
            'created_at',
            'updated_at',
        ]);

        $indexes = DB::select("select indexdef from pg_indexes where tablename in ('pii_dictionary_scopes', 'pii_dictionary_turns') and indexdef like '%(expires_at)%'");

        expect($indexes)->toHaveCount(2);
    });

    it('uses not null timestamptz, text envelopes, bigint revisions, and zero revision defaults', function (): void {
        $rows = collect(DB::select("select table_name, column_name, is_nullable, data_type, character_maximum_length, column_default from information_schema.columns where table_name in ('pii_dictionary_scopes', 'pii_dictionary_turns')"));
        $scopes = $rows->where('table_name', 'pii_dictionary_scopes')->keyBy('column_name');
        $turns = $rows->where('table_name', 'pii_dictionary_turns')->keyBy('column_name');

        expect($rows->every(fn (object $row): bool => $row->is_nullable === 'NO'))->toBeTrue();
        expect($scopes['chat_id']->data_type)->toBe('character varying')
            ->and((int) $scopes['chat_id']->character_maximum_length)->toBe(40)
            ->and($scopes['user_id']->data_type)->toBe('character varying')
            ->and((int) $scopes['user_id']->character_maximum_length)->toBe(40)
            ->and($scopes['workspace_id']->data_type)->toBe('character varying')
            ->and((int) $scopes['workspace_id']->character_maximum_length)->toBe(40)
            ->and($scopes['revision']->data_type)->toBe('bigint')
            ->and((string) $scopes['revision']->column_default)->toContain('0')
            ->and($scopes['envelope']->data_type)->toBe('text')
            ->and($scopes['expires_at']->data_type)->toBe('timestamp with time zone')
            ->and($scopes['created_at']->data_type)->toBe('timestamp with time zone')
            ->and($scopes['updated_at']->data_type)->toBe('timestamp with time zone');
        expect($turns['turn_id']->data_type)->toBe('character varying')
            ->and((int) $turns['turn_id']->character_maximum_length)->toBe(80)
            ->and($turns['claim_token']->data_type)->toBe('character varying')
            ->and((int) $turns['claim_token']->character_maximum_length)->toBe(80)
            ->and($turns['claim_fence']->data_type)->toBe('bigint')
            ->and($turns['revision']->data_type)->toBe('bigint')
            ->and((string) $turns['revision']->column_default)->toContain('0')
            ->and($turns['envelope']->data_type)->toBe('text')
            ->and($turns['expires_at']->data_type)->toBe('timestamp with time zone');
    });

    it('enforces the primary keys and foreign keys', function (): void {
        $chat = Chat::factory()->create();
        insertPiiSchemaJournal($chat, 'trn_schema_one');
        insertPiiSchemaScope($chat);
        insertPiiSchemaTurn($chat, 'trn_schema_one');

        expectPiiSchemaFailure(fn () => insertPiiSchemaScope($chat));
        expectPiiSchemaFailure(fn () => insertPiiSchemaTurn($chat, 'trn_schema_one'));

        $missingChat = Chat::factory()->create();
        expectPiiSchemaFailure(fn () => insertPiiSchemaScope($missingChat, ['chat_id' => 'cht_missing']));
        $missingUser = Chat::factory()->create();
        expectPiiSchemaFailure(fn () => insertPiiSchemaScope($missingUser, ['user_id' => 'usr_missing']));
        $missingWorkspace = Chat::factory()->create();
        expectPiiSchemaFailure(fn () => insertPiiSchemaScope($missingWorkspace, ['workspace_id' => 'wsp_missing']));
        $missingJournalChat = Chat::factory()->create();
        expectPiiSchemaFailure(fn () => insertPiiSchemaTurn($missingJournalChat, 'trn_missing_journal'));
        $missingTurnUser = Chat::factory()->create();
        insertPiiSchemaJournal($missingTurnUser, 'trn_schema_missing_user');
        expectPiiSchemaFailure(fn () => insertPiiSchemaTurn($missingTurnUser, 'trn_schema_missing_user', ['user_id' => 'usr_missing']));
        $missingTurnWorkspace = Chat::factory()->create();
        insertPiiSchemaJournal($missingTurnWorkspace, 'trn_schema_missing_workspace');
        expectPiiSchemaFailure(fn () => insertPiiSchemaTurn($missingTurnWorkspace, 'trn_schema_missing_workspace', ['workspace_id' => 'wsp_missing']));
        $missingTurnChat = Chat::factory()->create();
        insertPiiSchemaJournal($missingTurnChat, 'trn_schema_missing_chat');
        expectPiiSchemaFailure(fn () => insertPiiSchemaTurn($missingTurnChat, 'trn_schema_missing_chat', ['chat_id' => 'cht_missing']));
    });

    it('cascades scope deletion with its chat and turn deletion with its journal row', function (): void {
        $scopeChat = Chat::factory()->create();
        insertPiiSchemaScope($scopeChat);
        $scopeChat->delete();

        expect(DB::table('pii_dictionary_scopes')->count())->toBe(0);

        $turnChat = Chat::factory()->create();
        insertPiiSchemaJournal($turnChat, 'trn_schema_cascade');
        insertPiiSchemaTurn($turnChat, 'trn_schema_cascade');
        DB::table('execution_turn_journal')->where('turn_id', 'trn_schema_cascade')->delete();

        expect(DB::table('pii_dictionary_turns')->count())->toBe(0);

        $chat = Chat::factory()->create();
        insertPiiSchemaJournal($chat, 'trn_schema_chat_cascade');
        insertPiiSchemaScope($chat);
        insertPiiSchemaTurn($chat, 'trn_schema_chat_cascade');
        DB::table('execution_turn_journal')->where('turn_id', 'trn_schema_chat_cascade')->delete();
        $chat->delete();

        expect(DB::table('pii_dictionary_scopes')->count())->toBe(0)
            ->and(DB::table('pii_dictionary_turns')->count())->toBe(0);
    });

    it('rejects negative revisions and claim fences', function (): void {
        $scopeChat = Chat::factory()->create();
        expectPiiSchemaFailure(fn () => insertPiiSchemaScope($scopeChat, ['revision' => -1]));

        $turnChat = Chat::factory()->create();
        insertPiiSchemaJournal($turnChat, 'trn_schema_negative_revision');
        insertPiiSchemaJournal($turnChat, 'trn_schema_negative_fence');
        expectPiiSchemaFailure(fn () => insertPiiSchemaTurn($turnChat, 'trn_schema_negative_revision', ['revision' => -1]));
        expectPiiSchemaFailure(fn () => insertPiiSchemaTurn($turnChat, 'trn_schema_negative_fence', ['claim_fence' => -1]));
    });

    it('rolls back and recreates both tables', function (): void {
        $migration = require database_path('migrations/2026_10_17_000001_create_pii_dictionary_tables.php');

        $migration->down();

        expect(Schema::hasTable('pii_dictionary_scopes'))->toBeFalse()
            ->and(Schema::hasTable('pii_dictionary_turns'))->toBeFalse();

        $migration->up();

        expect(Schema::hasTable('pii_dictionary_scopes'))->toBeTrue()
            ->and(Schema::hasTable('pii_dictionary_turns'))->toBeTrue();
    });
});
