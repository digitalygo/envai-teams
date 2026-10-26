<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\ChatCronGuard;
use App\Models\ChatCronOccurrence;
use App\Models\User;
use App\Models\Workspace;
use Carbon\CarbonImmutable;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

function createChatCronsMigration(): object
{
    $files = glob(database_path('migrations/2026_10_25_000001_create_project_chat_crons_tables.php'));

    expect($files)->toHaveCount(1);

    return require $files[0];
}

function chatCronsColumn(string $table, string $column): ?array
{
    return collect(Schema::getColumns($table))->firstWhere('name', $column);
}

function chatCronsForeignKey(string $table, array $columns): ?array
{
    foreach (Schema::getForeignKeys($table) as $foreignKey) {
        if ($foreignKey['columns'] === $columns) {
            return $foreignKey;
        }
    }

    return null;
}

function chatCronExpectQueryFailure(callable $callback): void
{
    try {
        DB::transaction($callback);
    } catch (QueryException) {
        expect(true)->toBeTrue();

        return;
    }

    expect(false)->toBeTrue();
}

describe('chat crons schema', function (): void {
    it('creates the chat crons tables with the expected columns', function (): void {
        expect(Schema::hasTable('chat_crons'))->toBeTrue();
        expect(Schema::hasTable('chat_cron_occurrences'))->toBeTrue();
        expect(Schema::hasTable('chat_cron_guards'))->toBeTrue();

        expect(chatCronsColumn('chat_crons', 'id')['type'])->toBe('character varying(31)');
        expect(chatCronsColumn('chat_crons', 'project_id')['type'])->toBe('character varying(30)');
        expect(chatCronsColumn('chat_crons', 'api_key_id')['type'])->toBe('character varying(30)');
        expect(chatCronsColumn('chat_crons', 'user_id'))->toBeNull();
        expect(chatCronsColumn('chat_crons', 'prompt')['type'])->toBe('text');
        expect(chatCronsColumn('chat_crons', 'interval_minutes')['type'])->toBe('integer');
        expect(chatCronsColumn('chat_crons', 'daily_at')['type'])->toBe('character varying(5)');
        expect(chatCronsColumn('chat_crons', 'start_at')['type'])->toContain('with time zone');
        expect(chatCronsColumn('chat_crons', 'until')['type'])->toContain('with time zone');
        expect(chatCronsColumn('chat_crons', 'max_until')['nullable'])->toBeFalse();
        expect(chatCronsColumn('chat_crons', 'status')['default'])->toContain('active');
        expect(chatCronsColumn('chat_crons', 'scheduled_count')['default'])->toBe('0');
        expect(chatCronsColumn('chat_crons', 'delivery_count')['default'])->toBe('0');

        expect(chatCronsColumn('chat_cron_occurrences', 'id')['type'])->toBe('character varying(30)');
        expect(chatCronsColumn('chat_cron_occurrences', 'cron_id')['type'])->toBe('character varying(31)');
        expect(chatCronsColumn('chat_cron_occurrences', 'project_id')['type'])->toBe('character varying(30)');
        expect(chatCronsColumn('chat_cron_occurrences', 'api_key_id')['type'])->toBe('character varying(30)');
        expect(chatCronsColumn('chat_cron_occurrences', 'execution_api_key_id')['type'])->toBe('character varying(30)');
        expect(chatCronsColumn('chat_cron_occurrences', 'execution_api_key_id')['nullable'])->toBeTrue();
        expect(chatCronsColumn('chat_cron_occurrences', 'user_id'))->toBeNull();
        expect(chatCronsColumn('chat_cron_occurrences', 'scheduled_at')['type'])->toContain('with time zone');
        expect(chatCronsColumn('chat_cron_occurrences', 'scheduled_at')['nullable'])->toBeFalse();
        expect(chatCronsColumn('chat_cron_occurrences', 'prompt')['nullable'])->toBeTrue();
        expect(chatCronsColumn('chat_cron_occurrences', 'settings')['type'])->toBe('jsonb');
        expect(chatCronsColumn('chat_cron_occurrences', 'status')['default'])->toContain('pending');
        expect(chatCronsColumn('chat_cron_occurrences', 'attempts')['default'])->toBe('0');
        expect(chatCronsColumn('chat_cron_occurrences', 'lease_expires_at')['type'])->toContain('with time zone');
        expect(chatCronsColumn('chat_cron_occurrences', 'retry_at')['type'])->toContain('with time zone');
        expect(chatCronsColumn('chat_cron_occurrences', 'destination_chat_id')['nullable'])->toBeTrue();
        expect(chatCronsColumn('chat_cron_occurrences', 'dispatch_mode')['nullable'])->toBeTrue();
        expect(chatCronsColumn('chat_cron_occurrences', 'last_error_code')['type'])->toBe('character varying(255)');
        expect(chatCronsColumn('chat_cron_occurrences', 'last_error_code')['nullable'])->toBeTrue();

        expect(chatCronsColumn('chat_cron_guards', 'id')['type'])->toBe('character varying(30)');
        expect(chatCronsColumn('chat_cron_guards', 'cron_id')['type'])->toBe('character varying(31)');
        expect(chatCronsColumn('chat_cron_guards', 'protected_chat_id')['type'])->toBe('character varying(30)');
    });

    it('stores schedule and occurrence rows with their defaults', function (): void {
        $cron = ChatCron::factory()->create();
        $occurrence = ChatCronOccurrence::factory()->create(['cron_id' => $cron->getKey()]);

        expect($cron->status->value)->toBe('active');
        expect($cron->mode->value)->toBe('same_chat');
        expect($cron->scheduled_count)->toBe(0);
        expect($cron->delivery_count)->toBe(0);
        expect($occurrence->status->value)->toBe('pending');
        expect($occurrence->attempts)->toBe(0);
        expect($occurrence->project_id)->toBe($cron->project_id);
        expect($occurrence->api_key_id)->toBe($cron->api_key_id);
        expect($occurrence->execution_api_key_id)->toBeNull();
        expect($occurrence->settings)->toMatchArray([
            'interval_minutes' => 60,
            'daily_at' => null,
            'timezone' => null,
            'start_at' => null,
            'target_mode' => 'same_chat',
            'repeat_count' => 10,
            'until' => null,
        ]);
        expect($occurrence->last_error_code)->toBeNull();
    });

    it('stores the permanent failure reason of an occurrence', function (): void {
        $occurrence = ChatCronOccurrence::factory()->failed()->create(['last_error_code' => 'delivery_rejected']);

        expect($occurrence->refresh()->last_error_code)->toBe('delivery_rejected');
    });

    it('rejects an origin chat or api key outside the cron project and workspace', function (): void {
        $user = User::factory()->create();
        $workspace = cronWorkspaceFor($user);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);
        $foreignWorkspace = cronWorkspaceFor($user);
        $foreignChat = Chat::factory()->create(['workspace_id' => $foreignWorkspace->getKey(), 'project_id' => $foreignWorkspace->project_id]);
        $apiKey = ApiKey::factory()->create(['project_id' => $workspace->project_id]);
        $foreignApiKey = ApiKey::factory()->create(['project_id' => $foreignWorkspace->project_id]);

        chatCronExpectQueryFailure(fn () => ChatCron::factory()->create([
            'project_id' => $workspace->project_id,
            'api_key_id' => $apiKey->getKey(),
            'workspace_id' => $workspace->getKey(),
            'origin_chat_id' => $foreignChat->getKey(),
            'team_id' => $chat->team_id,
        ]));

        chatCronExpectQueryFailure(fn () => ChatCron::factory()->create([
            'project_id' => $workspace->project_id,
            'api_key_id' => $foreignApiKey->getKey(),
            'workspace_id' => $workspace->getKey(),
            'origin_chat_id' => $chat->getKey(),
            'team_id' => $chat->team_id,
        ]));

        expect(ChatCron::query()->count())->toBe(0);
    });

    it('dedupes commands per origin chat, turn and call', function (): void {
        $chat = Chat::factory()->create();
        ChatCron::factory()->forChat($chat)->create(['turn_id' => 'turn_1', 'call_id' => 'call_1']);

        chatCronExpectQueryFailure(fn () => ChatCron::factory()->forChat($chat)->create([
            'turn_id' => 'turn_1',
            'call_id' => 'call_1',
        ]));
    });

    it('scopes the command dedupe to the origin chat', function (): void {
        $first = Chat::factory()->create();
        $second = Chat::factory()->create();

        ChatCron::factory()->forChat($first)->create(['turn_id' => 'turn_1', 'call_id' => 'call_1']);
        ChatCron::factory()->forChat($second)->create(['turn_id' => 'turn_1', 'call_id' => 'call_1']);

        expect(ChatCron::query()->count())->toBe(2);
    });

    it('keeps cron creation open without a command scope', function (): void {
        $chat = Chat::factory()->create();

        ChatCron::factory()->forChat($chat)->create();
        ChatCron::factory()->forChat($chat)->create();

        expect(ChatCron::query()->where('origin_chat_id', $chat->getKey())->count())->toBe(2);
        expect(Schema::hasIndex('chat_crons', 'chat_crons_origin_chat_id_turn_id_call_id_unique'))->toBeTrue();
    });

    it('dedupes occurrences per cron and scheduled moment', function (): void {
        $cron = ChatCron::factory()->create();
        $scheduledAt = CarbonImmutable::parse('2026-01-15T10:00:00Z');

        ChatCronOccurrence::factory()->create(['cron_id' => $cron->getKey(), 'scheduled_at' => $scheduledAt]);

        chatCronExpectQueryFailure(fn () => ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'scheduled_at' => $scheduledAt,
        ]));

        expect(Schema::hasIndex('chat_cron_occurrences', 'chat_cron_occurrences_cron_id_scheduled_at_unique'))->toBeTrue();
    });

    it('uses project-scoped foreign keys and restricts guarded chat deletion', function (): void {
        $cron = ChatCron::factory()->create();
        ChatCronOccurrence::factory()->create(['cron_id' => $cron->getKey()]);
        ChatCronGuard::factory()->create(['cron_id' => $cron->getKey()]);

        $apiKeyScope = collect(Schema::getForeignKeys('chat_crons'))->first(static fn (array $foreignKey): bool => $foreignKey['foreign_table'] === 'api_keys'
            && in_array('project_id', $foreignKey['columns'], true)
            && in_array('api_key_id', $foreignKey['columns'], true));
        $originScope = collect(Schema::getForeignKeys('chat_crons'))->first(static fn (array $foreignKey): bool => $foreignKey['foreign_table'] === 'chats'
            && in_array('project_id', $foreignKey['columns'], true)
            && in_array('origin_chat_id', $foreignKey['columns'], true));
        $occurrenceScope = collect(Schema::getForeignKeys('chat_cron_occurrences'))->first(static fn (array $foreignKey): bool => $foreignKey['foreign_table'] === 'chat_crons'
            && in_array('project_id', $foreignKey['columns'], true)
            && in_array('api_key_id', $foreignKey['columns'], true)
            && in_array('cron_id', $foreignKey['columns'], true));
        $occurrenceDestinationScope = collect(Schema::getForeignKeys('chat_cron_occurrences'))->first(static fn (array $foreignKey): bool => $foreignKey['foreign_table'] === 'chats'
            && in_array('project_id', $foreignKey['columns'], true)
            && in_array('destination_chat_id', $foreignKey['columns'], true));
        $executionKeyScope = collect(Schema::getForeignKeys('chat_cron_occurrences'))->first(static fn (array $foreignKey): bool => $foreignKey['foreign_table'] === 'api_keys'
            && in_array('project_id', $foreignKey['columns'], true)
            && in_array('execution_api_key_id', $foreignKey['columns'], true));
        $guardedCrons = collect(Schema::getForeignKeys('chat_cron_guards'))->first(static fn (array $foreignKey): bool => $foreignKey['foreign_table'] === 'chat_crons' && in_array('cron_id', $foreignKey['columns'], true));
        $guardedChats = collect(Schema::getForeignKeys('chat_cron_guards'))->first(static fn (array $foreignKey): bool => $foreignKey['foreign_table'] === 'chats' && in_array('protected_chat_id', $foreignKey['columns'], true));

        expect($apiKeyScope)->not->toBeNull()
            ->and($originScope)->not->toBeNull()
            ->and($occurrenceScope)->not->toBeNull()
            ->and($occurrenceDestinationScope)->not->toBeNull()
            ->and($executionKeyScope)->not->toBeNull()
            ->and(chatCronsForeignKey('chat_crons', ['user_id']))->toBeNull()
            ->and(chatCronsColumn('chat_crons', 'user_id'))->toBeNull()
            ->and(chatCronsColumn('chat_cron_occurrences', 'user_id'))->toBeNull()
            ->and($guardedCrons['foreign_table'])->toBe('chat_crons')
            ->and($guardedCrons['on_delete'])->toBe('restrict')
            ->and($guardedChats['foreign_table'])->toBe('chats')
            ->and($guardedChats['on_delete'])->toBe('restrict');

        chatCronExpectQueryFailure(fn () => ChatCron::query()->whereKey($cron->getKey())->delete());
        chatCronExpectQueryFailure(fn () => Chat::withTrashed()->whereKey($cron->origin_chat_id)->firstOrFail()->forceDelete());

        ChatCronGuard::query()->where('cron_id', $cron->getKey())->delete();
        Chat::query()->whereKey($cron->origin_chat_id)->firstOrFail()->delete();

        expect(ChatCron::query()->count())->toBe(1);
        expect(ChatCronOccurrence::query()->count())->toBe(1);
    });

    it('keeps cron provenance when its key creator is removed', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create();
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);
        $apiKey = ApiKey::factory()->create([
            'project_id' => $workspace->project_id,
            'created_by_user_id' => $user->getKey(),
        ]);
        $cron = ChatCron::factory()->forChat($chat)->create(['api_key_id' => $apiKey->getKey()]);
        ChatCronGuard::factory()->create(['cron_id' => $cron->getKey()]);

        $user->delete();

        expect(Workspace::query()->whereKey($workspace->getKey())->exists())->toBeTrue()
            ->and(ChatCron::query()->whereKey($cron->getKey())->exists())->toBeTrue()
            ->and($apiKey->fresh()->created_by_user_id)->toBeNull()
            ->and(ChatCronGuard::query()->where('cron_id', $cron->getKey())->exists())->toBeTrue();
    });

    it('keeps the cron envelope immutable and its counters monotonic', function (): void {
        $cron = ChatCron::factory()->create();
        $otherChat = Chat::factory()->create();
        $otherApiKey = ApiKey::factory()->create(['project_id' => $cron->project_id]);

        chatCronExpectQueryFailure(fn () => DB::table('chat_crons')->where('id', $cron->getKey())->update([
            'max_until' => now()->addDays(60),
        ]));
        chatCronExpectQueryFailure(fn () => DB::table('chat_crons')->where('id', $cron->getKey())->update([
            'created_at' => now()->subDay(),
        ]));
        chatCronExpectQueryFailure(fn () => DB::table('chat_crons')->where('id', $cron->getKey())->update([
            'project_id' => $otherChat->project_id,
        ]));
        chatCronExpectQueryFailure(fn () => DB::table('chat_crons')->where('id', $cron->getKey())->update([
            'api_key_id' => $otherApiKey->getKey(),
        ]));
        chatCronExpectQueryFailure(fn () => DB::table('chat_crons')->where('id', $cron->getKey())->update([
            'origin_chat_id' => $otherChat->getKey(),
        ]));

        DB::table('chat_crons')->where('id', $cron->getKey())->update([
            'scheduled_count' => 5,
            'delivery_count' => 2,
            'prompt' => 'Updated prompt',
            'next_due_at' => now()->addMinutes(5),
        ]);

        chatCronExpectQueryFailure(fn () => DB::table('chat_crons')->where('id', $cron->getKey())->update([
            'scheduled_count' => 4,
        ]));
        chatCronExpectQueryFailure(fn () => DB::table('chat_crons')->where('id', $cron->getKey())->update([
            'delivery_count' => 1,
        ]));

        $cron->refresh();

        expect($cron->scheduled_count)->toBe(5);
        expect($cron->delivery_count)->toBe(2);
        expect($cron->prompt)->toBe('Updated prompt');
    });

    it('keeps the occurrence snapshot immutable except for prompt purging', function (): void {
        $cron = ChatCron::factory()->create();
        $occurrence = ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'prompt' => 'scheduled prompt',
            'status' => 'admitted',
            'execution_api_key_id' => $cron->api_key_id,
            'turn_id' => 'turn-snapshot',
            'dispatch_mode' => 'turn_started',
        ]);
        $otherApiKey = ApiKey::factory()->create();
        $sameProjectApiKey = ApiKey::factory()->create(['project_id' => $cron->project_id]);

        chatCronExpectQueryFailure(fn () => DB::table('chat_cron_occurrences')->where('id', $occurrence->getKey())->update([
            'prompt' => 'changed prompt',
        ]));
        chatCronExpectQueryFailure(fn () => DB::table('chat_cron_occurrences')->where('id', $occurrence->getKey())->update([
            'prompt' => null,
        ]));
        chatCronExpectQueryFailure(fn () => DB::table('chat_cron_occurrences')->where('id', $occurrence->getKey())->update([
            'project_id' => $otherApiKey->project_id,
        ]));
        chatCronExpectQueryFailure(fn () => DB::table('chat_cron_occurrences')->where('id', $occurrence->getKey())->update([
            'api_key_id' => $sameProjectApiKey->getKey(),
        ]));
        chatCronExpectQueryFailure(fn () => DB::table('chat_cron_occurrences')->where('id', $occurrence->getKey())->update([
            'execution_api_key_id' => $sameProjectApiKey->getKey(),
        ]));
        chatCronExpectQueryFailure(fn () => DB::table('chat_cron_occurrences')->where('id', $occurrence->getKey())->update([
            'scheduled_at' => now()->addHour(),
        ]));
        chatCronExpectQueryFailure(fn () => DB::table('chat_cron_occurrences')->where('id', $occurrence->getKey())->update([
            'settings' => json_encode([
                'interval_minutes' => 61,
                'daily_at' => null,
                'timezone' => null,
                'start_at' => null,
                'target_mode' => 'same_chat',
                'repeat_count' => 10,
                'until' => null,
            ], JSON_THROW_ON_ERROR),
        ]));

        DB::table('chat_cron_occurrences')->where('id', $occurrence->getKey())->update([
            'prompt' => null,
            'status' => 'delivered',
        ]);

        expect(DB::table('chat_cron_occurrences')->where('id', $occurrence->getKey())->value('prompt'))->toBeNull();
        expect($occurrence->refresh()->isTerminal())->toBeTrue();
    });

    it('blocks refilling a purged occurrence prompt', function (): void {
        $occurrence = ChatCronOccurrence::factory()->delivered()->create(['prompt' => null]);

        chatCronExpectQueryFailure(fn () => DB::table('chat_cron_occurrences')->where('id', $occurrence->getKey())->update([
            'prompt' => 'restored prompt',
        ]));
    });

    it('keeps the occurrence destination, payer and admission stable once set', function (): void {
        $cron = ChatCron::factory()->newChat()->create();
        $destination = Chat::factory()->create([
            'workspace_id' => $cron->workspace_id,
            'project_id' => $cron->project_id,
            'team_id' => $cron->team_id,
        ]);
        $occurrence = ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'status' => 'admitted',
            'execution_api_key_id' => $cron->api_key_id,
            'destination_chat_id' => $destination->getKey(),
            'turn_id' => 'turn_1',
            'dispatch_mode' => 'turn_started',
        ]);
        $otherChat = Chat::factory()->create([
            'workspace_id' => $cron->workspace_id,
            'project_id' => $cron->project_id,
            'team_id' => $cron->team_id,
        ]);
        $otherApiKey = ApiKey::factory()->create(['project_id' => $cron->project_id]);

        chatCronExpectQueryFailure(fn () => DB::table('chat_cron_occurrences')->where('id', $occurrence->getKey())->update([
            'destination_chat_id' => $otherChat->getKey(),
        ]));
        chatCronExpectQueryFailure(fn () => DB::table('chat_cron_occurrences')->where('id', $occurrence->getKey())->update([
            'turn_id' => 'turn_2',
        ]));
        chatCronExpectQueryFailure(fn () => DB::table('chat_cron_occurrences')->where('id', $occurrence->getKey())->update([
            'dispatch_mode' => 'turn_injected',
        ]));

        chatCronExpectQueryFailure(fn () => DB::table('chat_cron_occurrences')->where('id', $occurrence->getKey())->update([
            'execution_api_key_id' => $otherApiKey->getKey(),
        ]));

        $pending = ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'scheduled_at' => now()->addMinute(),
        ]);

        DB::table('chat_cron_occurrences')->where('id', $pending->getKey())->update([
            'status' => 'admitted',
            'execution_api_key_id' => $cron->api_key_id,
            'destination_chat_id' => $otherChat->getKey(),
            'turn_id' => 'turn_3',
            'dispatch_mode' => 'turn_injected',
            'attempts' => 2,
        ]);

        expect($pending->refresh()->destination_chat_id)->toBe($otherChat->getKey());
        expect($pending->turn_id)->toBe('turn_3');
        expect($pending->dispatch_mode->value)->toBe('turn_injected');
        expect($pending->attempts)->toBe(2);
    });

    it('rolls the schema down and back up', function (): void {
        $cron = ChatCron::factory()->create();
        ChatCronOccurrence::factory()->create(['cron_id' => $cron->getKey()]);
        ChatCronGuard::factory()->create(['cron_id' => $cron->getKey()]);

        $migration = createChatCronsMigration();
        $migration->down();

        expect(Schema::hasTable('chat_crons'))->toBeFalse();
        expect(Schema::hasTable('chat_cron_occurrences'))->toBeFalse();
        expect(Schema::hasTable('chat_cron_guards'))->toBeFalse();
        expect(DB::select("select proname from pg_proc where proname like 'chat_cron%' and pronamespace = current_schema()::regnamespace"))->toBe([]);

        $migration->up();

        expect(Schema::hasTable('chat_crons'))->toBeTrue();
        expect(Schema::hasTable('chat_cron_occurrences'))->toBeTrue();
        expect(Schema::hasTable('chat_cron_guards'))->toBeTrue();
        expect(DB::table('chat_crons')->count())->toBe(0);
        expect(DB::table('chat_cron_occurrences')->count())->toBe(0);
    });
});
