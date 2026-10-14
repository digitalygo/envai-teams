<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\ChatCronGuard;
use App\Models\ChatCronOccurrence;
use App\Models\Team;
use App\Models\User;
use App\Models\Workspace;
use Carbon\CarbonImmutable;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

function createChatCronsMigration(): object
{
    $files = glob(database_path('migrations/*_create_chat_crons_tables.php'));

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

    it('rejects an origin chat outside the cron owner or workspace', function (): void {
        $owner = User::factory()->create();
        $firstWorkspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);
        $secondWorkspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);
        $foreignChat = Chat::factory()->create(['workspace_id' => $secondWorkspace->getKey()]);

        chatCronExpectQueryFailure(fn () => ChatCron::factory()->create([
            'workspace_id' => $firstWorkspace->getKey(),
            'user_id' => $owner->getKey(),
            'origin_chat_id' => $foreignChat->getKey(),
        ]));

        $foreignOwner = User::factory()->create();
        $foreignWorkspace = Workspace::factory()->create(['user_id' => $foreignOwner->getKey()]);
        $foreignTeam = Team::factory()->create(['user_id' => $foreignOwner->getKey()]);

        chatCronExpectQueryFailure(fn () => ChatCron::factory()->create([
            'workspace_id' => $foreignWorkspace->getKey(),
            'user_id' => $foreignOwner->getKey(),
            'origin_chat_id' => $foreignChat->getKey(),
            'team_id' => $foreignTeam->getKey(),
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

    it('cascades crons from their parents and restricts guarded chats', function (): void {
        $cron = ChatCron::factory()->create();
        ChatCronOccurrence::factory()->create(['cron_id' => $cron->getKey()]);
        ChatCronGuard::factory()->create(['cron_id' => $cron->getKey()]);

        $users = chatCronsForeignKey('chat_crons', ['user_id']);
        $workspaces = chatCronsForeignKey('chat_crons', ['workspace_id', 'user_id']);
        $teams = chatCronsForeignKey('chat_crons', ['team_id', 'user_id']);
        $origins = chatCronsForeignKey('chat_crons', ['workspace_id', 'origin_chat_id', 'user_id']);

        expect($users['foreign_table'])->toBe('users');
        expect($users['on_delete'])->toBe('cascade');
        expect($workspaces['foreign_table'])->toBe('workspaces');
        expect($workspaces['on_delete'])->toBe('cascade');
        expect($teams['foreign_table'])->toBe('teams');
        expect($teams['on_delete'])->toBe('cascade');
        expect($origins['foreign_table'])->toBe('chats');
        expect($origins['foreign_columns'])->toBe(['workspace_id', 'id', 'user_id']);
        expect($origins['on_delete'])->toBe('cascade');
        expect(chatCronsForeignKey('chat_crons', ['origin_chat_id']))->toBeNull();

        $crons = chatCronsForeignKey('chat_cron_occurrences', ['cron_id']);
        $destinations = chatCronsForeignKey('chat_cron_occurrences', ['destination_chat_id']);
        $guardedCrons = chatCronsForeignKey('chat_cron_guards', ['cron_id']);
        $guardedChats = chatCronsForeignKey('chat_cron_guards', ['protected_chat_id']);

        expect($crons['foreign_table'])->toBe('chat_crons');
        expect($crons['on_delete'])->toBe('cascade');
        expect($destinations['foreign_table'])->toBe('chats');
        expect($destinations['on_delete'])->toBe('cascade');
        expect($guardedCrons['foreign_table'])->toBe('chat_crons');
        expect($guardedCrons['on_delete'])->toBe('restrict');
        expect($guardedChats['foreign_table'])->toBe('chats');
        expect($guardedChats['on_delete'])->toBe('restrict');

        chatCronExpectQueryFailure(fn () => Chat::query()->whereKey($cron->origin_chat_id)->firstOrFail()->delete());
        chatCronExpectQueryFailure(fn () => ChatCron::query()->whereKey($cron->getKey())->delete());

        ChatCronGuard::query()->where('cron_id', $cron->getKey())->delete();

        Chat::query()->whereKey($cron->origin_chat_id)->firstOrFail()->delete();

        expect(ChatCron::query()->count())->toBe(0);
        expect(ChatCronOccurrence::query()->count())->toBe(0);
    });

    it('blocks workspace and owner deletion while a guard exists', function (): void {
        $cron = ChatCron::factory()->create();
        ChatCronGuard::factory()->create(['cron_id' => $cron->getKey()]);

        chatCronExpectQueryFailure(fn () => Workspace::query()->whereKey($cron->workspace_id)->firstOrFail()->delete());
        chatCronExpectQueryFailure(fn () => User::query()->whereKey($cron->user_id)->firstOrFail()->delete());

        expect(Workspace::query()->whereKey($cron->workspace_id)->exists())->toBeTrue();
        expect(User::query()->whereKey($cron->user_id)->exists())->toBeTrue();
    });

    it('keeps the cron envelope immutable and its counters monotonic', function (): void {
        $cron = ChatCron::factory()->create();
        $otherChat = Chat::factory()->create();

        chatCronExpectQueryFailure(fn () => DB::table('chat_crons')->where('id', $cron->getKey())->update([
            'max_until' => now()->addDays(60),
        ]));
        chatCronExpectQueryFailure(fn () => DB::table('chat_crons')->where('id', $cron->getKey())->update([
            'created_at' => now()->subDay(),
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
        $occurrence = ChatCronOccurrence::factory()->create(['prompt' => 'scheduled prompt']);

        chatCronExpectQueryFailure(fn () => DB::table('chat_cron_occurrences')->where('id', $occurrence->getKey())->update([
            'prompt' => 'changed prompt',
        ]));
        chatCronExpectQueryFailure(fn () => DB::table('chat_cron_occurrences')->where('id', $occurrence->getKey())->update([
            'prompt' => null,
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

    it('keeps the occurrence destination and admission stable once set', function (): void {
        $occurrence = ChatCronOccurrence::factory()->create([
            'destination_chat_id' => Chat::factory()->create()->getKey(),
            'turn_id' => 'turn_1',
            'dispatch_mode' => 'turn_started',
        ]);
        $otherChat = Chat::factory()->create();

        chatCronExpectQueryFailure(fn () => DB::table('chat_cron_occurrences')->where('id', $occurrence->getKey())->update([
            'destination_chat_id' => $otherChat->getKey(),
        ]));
        chatCronExpectQueryFailure(fn () => DB::table('chat_cron_occurrences')->where('id', $occurrence->getKey())->update([
            'turn_id' => 'turn_2',
        ]));
        chatCronExpectQueryFailure(fn () => DB::table('chat_cron_occurrences')->where('id', $occurrence->getKey())->update([
            'dispatch_mode' => 'turn_injected',
        ]));

        $pending = ChatCronOccurrence::factory()->create();

        DB::table('chat_cron_occurrences')->where('id', $pending->getKey())->update([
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
        expect(DB::select("select proname from pg_proc where proname in ('chat_crons_immutable_envelope', 'chat_cron_occurrences_immutable_snapshot')"))->toBe([]);

        $migration->up();

        expect(Schema::hasTable('chat_crons'))->toBeTrue();
        expect(Schema::hasTable('chat_cron_occurrences'))->toBeTrue();
        expect(Schema::hasTable('chat_cron_guards'))->toBeTrue();
        expect(DB::table('chat_crons')->count())->toBe(0);
        expect(DB::table('chat_cron_occurrences')->count())->toBe(0);
    });
});
