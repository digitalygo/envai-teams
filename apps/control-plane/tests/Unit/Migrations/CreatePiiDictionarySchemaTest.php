<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\Chat;
use App\Models\User;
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

function insertPiiSchemaJournal(Chat $chat, string $turnId, ?string $apiKeyId = null): string
{
    $resolvedApiKeyId = $apiKeyId ?? ApiKey::factory()->create(['project_id' => $chat->project_id])->getKey();

    DB::table('execution_turn_journal')->insert([
        'turn_id' => $turnId,
        'chat_id' => $chat->getKey(),
        'project_id' => $chat->project_id,
        'api_key_id' => $resolvedApiKeyId,
        'workspace_id' => $chat->workspace_id,
        'team_id' => $chat->team_id,
        'status' => 'completed',
        'started_at' => now(),
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    return $resolvedApiKeyId;
}

function insertPiiSchemaScope(Chat $chat, array $overrides = []): void
{
    DB::table('pii_dictionary_scopes')->insert([
        'chat_id' => $chat->getKey(),
        'project_id' => $chat->project_id,
        'workspace_id' => $chat->workspace_id,
        'revision' => 0,
        'envelope' => 'ciphertext',
        'expires_at' => now()->addDay(),
        'created_at' => now(),
        'updated_at' => now(),
        ...$overrides,
    ]);
}

function insertPiiSchemaTurn(Chat $chat, string $turnId, string $apiKeyId, array $overrides = []): void
{
    DB::table('pii_dictionary_turns')->insert([
        'turn_id' => $turnId,
        'chat_id' => $chat->getKey(),
        'project_id' => $chat->project_id,
        'workspace_id' => $chat->workspace_id,
        'api_key_id' => $apiKeyId,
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
    it('creates both tables with the shared fixed project-tenancy columns and indexes', function (): void {
        expect(Schema::hasTable('pii_dictionary_scopes'))->toBeTrue()
            ->and(Schema::hasTable('pii_dictionary_turns'))->toBeTrue();

        expect(Schema::getColumnListing('pii_dictionary_scopes'))->toBe([
            'chat_id',
            'workspace_id',
            'revision',
            'envelope',
            'expires_at',
            'created_at',
            'updated_at',
            'project_id',
            'pin_required',
        ]);
        expect(Schema::getColumnListing('pii_dictionary_turns'))->toBe([
            'turn_id',
            'chat_id',
            'workspace_id',
            'claim_token',
            'claim_fence',
            'revision',
            'envelope',
            'expires_at',
            'created_at',
            'updated_at',
            'project_id',
            'api_key_id',
        ]);

        expect(Schema::hasColumn('pii_dictionary_scopes', 'user_id'))->toBeFalse()
            ->and(Schema::hasColumn('pii_dictionary_turns', 'user_id'))->toBeFalse();

        $expiryIndexes = DB::select("select indexdef from pg_indexes where tablename in ('pii_dictionary_scopes', 'pii_dictionary_turns') and indexdef like '%(expires_at)%'");
        $scopeProjectIndexes = DB::select("select indexdef from pg_indexes where tablename = 'pii_dictionary_scopes' and indexdef like '%(project_id, workspace_id, chat_id)%'");
        $turnProjectIndexes = DB::select("select indexdef from pg_indexes where tablename = 'pii_dictionary_turns' and indexdef like '%(project_id, api_key_id)%'");

        expect($expiryIndexes)->toHaveCount(2)
            ->and($scopeProjectIndexes)->toHaveCount(1)
            ->and($turnProjectIndexes)->toHaveCount(1);
    });

    it('uses not null timestamptz, text envelopes, bigint revisions, and zero revision defaults', function (): void {
        $rows = collect(DB::select("select table_name, column_name, is_nullable, data_type, character_maximum_length, column_default from information_schema.columns where table_name in ('pii_dictionary_scopes', 'pii_dictionary_turns')"));
        $scopes = $rows->where('table_name', 'pii_dictionary_scopes')->keyBy('column_name');
        $turns = $rows->where('table_name', 'pii_dictionary_turns')->keyBy('column_name');

        expect($rows->every(fn (object $row): bool => $row->is_nullable === 'NO'))->toBeTrue();
        expect($scopes['chat_id']->data_type)->toBe('character varying')
            ->and((int) $scopes['chat_id']->character_maximum_length)->toBe(40)
            ->and($scopes['workspace_id']->data_type)->toBe('character varying')
            ->and((int) $scopes['workspace_id']->character_maximum_length)->toBe(40)
            ->and($scopes['project_id']->data_type)->toBe('character varying')
            ->and((int) $scopes['project_id']->character_maximum_length)->toBe(30)
            ->and($scopes['revision']->data_type)->toBe('bigint')
            ->and((string) $scopes['revision']->column_default)->toContain('0')
            ->and($scopes['pin_required']->is_nullable)->toBe('NO')
            ->and($scopes['pin_required']->data_type)->toBe('boolean')
            ->and((string) $scopes['pin_required']->column_default)->toBe('false')
            ->and($scopes['envelope']->data_type)->toBe('text')
            ->and($scopes['expires_at']->data_type)->toBe('timestamp with time zone')
            ->and($scopes['created_at']->data_type)->toBe('timestamp with time zone')
            ->and($scopes['updated_at']->data_type)->toBe('timestamp with time zone');
        expect($turns['turn_id']->data_type)->toBe('character varying')
            ->and((int) $turns['turn_id']->character_maximum_length)->toBe(80)
            ->and($turns['chat_id']->data_type)->toBe('character varying')
            ->and((int) $turns['chat_id']->character_maximum_length)->toBe(40)
            ->and($turns['workspace_id']->data_type)->toBe('character varying')
            ->and((int) $turns['workspace_id']->character_maximum_length)->toBe(40)
            ->and($turns['project_id']->data_type)->toBe('character varying')
            ->and((int) $turns['project_id']->character_maximum_length)->toBe(30)
            ->and($turns['api_key_id']->data_type)->toBe('character varying')
            ->and((int) $turns['api_key_id']->character_maximum_length)->toBe(30)
            ->and($turns['claim_token']->data_type)->toBe('character varying')
            ->and((int) $turns['claim_token']->character_maximum_length)->toBe(80)
            ->and($turns['claim_fence']->data_type)->toBe('bigint')
            ->and($turns['revision']->data_type)->toBe('bigint')
            ->and((string) $turns['revision']->column_default)->toContain('0')
            ->and($turns['envelope']->data_type)->toBe('text')
            ->and($turns['expires_at']->data_type)->toBe('timestamp with time zone')
            ->and($turns['created_at']->data_type)->toBe('timestamp with time zone')
            ->and($turns['updated_at']->data_type)->toBe('timestamp with time zone');
    });

    it('enforces primary keys, foreign keys, and project provenance', function (): void {
        $chat = Chat::factory()->create();
        $apiKeyId = insertPiiSchemaJournal($chat, 'trn_schema_one');
        insertPiiSchemaScope($chat);
        insertPiiSchemaTurn($chat, 'trn_schema_one', $apiKeyId);

        expectPiiSchemaFailure(fn () => insertPiiSchemaScope($chat));
        expectPiiSchemaFailure(fn () => insertPiiSchemaTurn($chat, 'trn_schema_one', $apiKeyId));

        $missingChat = Chat::factory()->create();
        expectPiiSchemaFailure(fn () => insertPiiSchemaScope($missingChat, ['chat_id' => 'cht_missing']));
        $missingProject = Chat::factory()->create();
        expectPiiSchemaFailure(fn () => insertPiiSchemaScope($missingProject, ['project_id' => 'prj_missing']));
        $missingWorkspace = Chat::factory()->create();
        expectPiiSchemaFailure(fn () => insertPiiSchemaScope($missingWorkspace, ['workspace_id' => 'wsp_missing']));

        $missingJournalChat = Chat::factory()->create();
        $missingJournalKeyId = ApiKey::factory()->create(['project_id' => $missingJournalChat->project_id])->getKey();
        expectPiiSchemaFailure(fn () => insertPiiSchemaTurn($missingJournalChat, 'trn_missing_journal', $missingJournalKeyId));

        $missingTurnProject = Chat::factory()->create();
        $missingTurnProjectKey = insertPiiSchemaJournal($missingTurnProject, 'trn_schema_missing_project');
        expectPiiSchemaFailure(fn () => insertPiiSchemaTurn($missingTurnProject, 'trn_schema_missing_project', $missingTurnProjectKey, ['project_id' => 'prj_missing']));

        $missingTurnWorkspace = Chat::factory()->create();
        $missingTurnWorkspaceKey = insertPiiSchemaJournal($missingTurnWorkspace, 'trn_schema_missing_workspace');
        expectPiiSchemaFailure(fn () => insertPiiSchemaTurn($missingTurnWorkspace, 'trn_schema_missing_workspace', $missingTurnWorkspaceKey, ['workspace_id' => 'wsp_missing']));

        $missingTurnChat = Chat::factory()->create();
        $missingTurnChatKey = insertPiiSchemaJournal($missingTurnChat, 'trn_schema_missing_chat');
        expectPiiSchemaFailure(fn () => insertPiiSchemaTurn($missingTurnChat, 'trn_schema_missing_chat', $missingTurnChatKey, ['chat_id' => 'cht_missing']));

        $missingTurnKey = Chat::factory()->create();
        insertPiiSchemaJournal($missingTurnKey, 'trn_schema_missing_key');
        expectPiiSchemaFailure(fn () => insertPiiSchemaTurn($missingTurnKey, 'trn_schema_missing_key', 'key_missing'));

        $otherChat = Chat::factory()->create();
        $otherApiKeyId = ApiKey::factory()->create(['project_id' => $otherChat->project_id])->getKey();

        $crossScopeChat = Chat::factory()->create();
        expectPiiSchemaFailure(fn () => insertPiiSchemaScope($crossScopeChat, ['project_id' => $otherChat->project_id]));
        expectPiiSchemaFailure(fn () => insertPiiSchemaScope($crossScopeChat, [
            'project_id' => $otherChat->project_id,
            'workspace_id' => $otherChat->workspace_id,
        ]));

        $crossTurnChat = Chat::factory()->create();
        $crossTurnKeyId = insertPiiSchemaJournal($crossTurnChat, 'trn_schema_cross_project');
        expectPiiSchemaFailure(fn () => insertPiiSchemaTurn($crossTurnChat, 'trn_schema_cross_project', $crossTurnKeyId, ['project_id' => $otherChat->project_id]));
        expectPiiSchemaFailure(fn () => insertPiiSchemaTurn($crossTurnChat, 'trn_schema_cross_project', $crossTurnKeyId, ['workspace_id' => $otherChat->workspace_id]));
        expectPiiSchemaFailure(fn () => insertPiiSchemaTurn($crossTurnChat, 'trn_schema_cross_project', $otherApiKeyId));
        expectPiiSchemaFailure(fn () => DB::table('api_keys')->where('id', $apiKeyId)->delete());
    });

    it('cascades scope deletion with its chat and turn deletion with its journal row', function (): void {
        $scopeChat = Chat::factory()->create();
        insertPiiSchemaScope($scopeChat);
        $scopeChat->forceDelete();

        expect(DB::table('pii_dictionary_scopes')->count())->toBe(0);

        $turnChat = Chat::factory()->create();
        $turnKeyId = insertPiiSchemaJournal($turnChat, 'trn_schema_cascade');
        insertPiiSchemaTurn($turnChat, 'trn_schema_cascade', $turnKeyId);
        DB::table('execution_turn_journal')->where('turn_id', 'trn_schema_cascade')->delete();

        expect(DB::table('pii_dictionary_turns')->count())->toBe(0);

        $chat = Chat::factory()->create();
        $chatKeyId = insertPiiSchemaJournal($chat, 'trn_schema_chat_cascade');
        insertPiiSchemaScope($chat);
        insertPiiSchemaTurn($chat, 'trn_schema_chat_cascade', $chatKeyId);
        DB::table('execution_turn_journal')->where('turn_id', 'trn_schema_chat_cascade')->delete();
        $chat->forceDelete();

        expect(DB::table('pii_dictionary_scopes')->count())->toBe(0)
            ->and(DB::table('pii_dictionary_turns')->count())->toBe(0);
    });

    it('rejects negative revisions and claim fences', function (): void {
        $scopeChat = Chat::factory()->create();
        expectPiiSchemaFailure(fn () => insertPiiSchemaScope($scopeChat, ['revision' => -1]));

        $turnChat = Chat::factory()->create();
        $revKeyId = insertPiiSchemaJournal($turnChat, 'trn_schema_negative_revision');
        $fenceKeyId = insertPiiSchemaJournal($turnChat, 'trn_schema_negative_fence');
        expectPiiSchemaFailure(fn () => insertPiiSchemaTurn($turnChat, 'trn_schema_negative_revision', $revKeyId, ['revision' => -1]));
        expectPiiSchemaFailure(fn () => insertPiiSchemaTurn($turnChat, 'trn_schema_negative_fence', $fenceKeyId, ['claim_fence' => -1]));
    });

    it('aborts project-tenancy migration and rollback when nonempty rows exist while preserving data', function (): void {
        $projectTenancyMigration = require database_path('migrations/2026_11_06_000001_move_pii_dictionary_to_project_tenancy.php');

        $chat = Chat::factory()->create();
        $apiKeyId = insertPiiSchemaJournal($chat, 'trn_schema_nonempty_guard');
        insertPiiSchemaScope($chat);
        insertPiiSchemaTurn($chat, 'trn_schema_nonempty_guard', $apiKeyId);

        expect(fn () => $projectTenancyMigration->down())
            ->toThrow(RuntimeException::class, 'PII dictionary project-tenancy rollback preflight failed and no schema was changed');

        expect(Schema::hasColumn('pii_dictionary_scopes', 'project_id'))->toBeTrue()
            ->and(Schema::hasColumn('pii_dictionary_turns', 'api_key_id'))->toBeTrue()
            ->and(DB::table('pii_dictionary_scopes')->where('chat_id', $chat->getKey())->exists())->toBeTrue()
            ->and(DB::table('pii_dictionary_turns')->where('turn_id', 'trn_schema_nonempty_guard')->exists())->toBeTrue();

        DB::table('pii_dictionary_turns')->where('turn_id', 'trn_schema_nonempty_guard')->delete();
        DB::table('pii_dictionary_scopes')->where('chat_id', $chat->getKey())->delete();

        $projectTenancyMigration->down();

        $legacyUserId = User::factory()->create()->getKey();

        DB::table('pii_dictionary_scopes')->insert([
            'chat_id' => $chat->getKey(),
            'user_id' => $legacyUserId,
            'workspace_id' => $chat->workspace_id,
            'revision' => 0,
            'envelope' => 'legacy-ciphertext',
            'expires_at' => now()->addDay(),
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        expect(fn () => $projectTenancyMigration->up())
            ->toThrow(RuntimeException::class, 'PII dictionary project-tenancy preflight failed and no schema was changed');

        expect(Schema::hasColumn('pii_dictionary_scopes', 'user_id'))->toBeTrue()
            ->and(Schema::hasColumn('pii_dictionary_scopes', 'project_id'))->toBeFalse()
            ->and(DB::table('pii_dictionary_scopes')->where('chat_id', $chat->getKey())->value('envelope'))->toBe('legacy-ciphertext');

        DB::table('pii_dictionary_scopes')->where('chat_id', $chat->getKey())->delete();
        $projectTenancyMigration->up();
    });

    it('rolls back and recreates both tables', function (): void {
        $createMigration = require database_path('migrations/2026_10_17_000001_create_pii_dictionary_tables.php');
        $projectTenancyMigration = require database_path('migrations/2026_11_06_000001_move_pii_dictionary_to_project_tenancy.php');

        $projectTenancyMigration->down();
        $createMigration->down();

        expect(Schema::hasTable('pii_dictionary_scopes'))->toBeFalse()
            ->and(Schema::hasTable('pii_dictionary_turns'))->toBeFalse();

        $createMigration->up();
        $projectTenancyMigration->up();

        expect(Schema::hasTable('pii_dictionary_scopes'))->toBeTrue()
            ->and(Schema::hasTable('pii_dictionary_turns'))->toBeTrue()
            ->and(Schema::hasColumn('pii_dictionary_scopes', 'project_id'))->toBeTrue()
            ->and(Schema::hasColumn('pii_dictionary_turns', 'api_key_id'))->toBeTrue();
    });
});
