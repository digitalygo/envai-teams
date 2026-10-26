<?php

declare(strict_types=1);

use App\Jobs\PruneChatContexts;
use App\Models\ApiKey;
use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\ChatCronOccurrence;
use App\Models\User;
use Illuminate\Database\Events\QueryExecuted;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

function pruneContextChat(): Chat
{
    $user = User::factory()->create();
    $workspace = cronWorkspaceFor($user);

    return Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);
}

function insertPrunableContext(Chat $chat, DateTimeInterface $updatedAt): void
{
    DB::table('chat_contexts')->insert([
        'chat_id' => $chat->getKey(),
        'project_id' => $chat->project_id,
        'workspace_id' => $chat->workspace_id,
        'context' => json_encode([], JSON_THROW_ON_ERROR),
        'updated_at' => $updatedAt,
    ]);
}

function pruneChatContexts(): void
{
    app(PruneChatContexts::class)->handle();
}

function mockPruneChatCronTableState(array $presentTables): void
{
    foreach (['chat_crons', 'chat_cron_occurrences', 'chat_cron_guards'] as $table) {
        Schema::shouldReceive('hasTable')
            ->once()
            ->with($table)
            ->andReturn(in_array($table, $presentTables, true));
    }
}

describe('Prune chat contexts with chat crons', function (): void {
    it('keeps contexts of chats with an active cron and removes the others', function (): void {
        $this->freezeTime();

        $protected = pruneContextChat();
        $deletable = pruneContextChat();

        $cron = ChatCron::factory()->forChat($protected)->create(['status' => 'active']);
        insertPrunableContext($protected, now()->subDays(30));
        insertPrunableContext($deletable, now()->subDays(30));

        pruneChatContexts();

        expect(DB::table('chat_contexts')->where('chat_id', $protected->getKey())->exists())->toBeTrue()
            ->and(DB::table('chat_contexts')->where('chat_id', $deletable->getKey())->exists())->toBeFalse();

        expect($cron->fresh()->status->value)->toBe('active');
    });

    it('keeps contexts guarded by a receipt even when the cron is terminal', function (): void {
        $this->freezeTime();

        $chat = pruneContextChat();
        $cron = ChatCron::factory()->forChat($chat)->cancelled()->create();
        ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'scheduled_at' => now(),
            'status' => 'admitted',
            'execution_api_key_id' => $cron->api_key_id,
            'turn_id' => 'turn-1',
            'dispatch_mode' => 'turn_started',
        ]);

        DB::table('chat_cron_guards')->insert([
            'id' => 'cgd_01j5abcdefghjkmnpqrstvwxyz',
            'cron_id' => $cron->getKey(),
            'protected_chat_id' => $chat->getKey(),
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        insertPrunableContext($chat, now()->subDays(30));

        pruneChatContexts();

        expect(DB::table('chat_contexts')->where('chat_id', $chat->getKey())->exists())->toBeTrue();
    });

    it('keeps a terminal occurrence context with a running turn even when its guard row is missing', function (): void {
        $this->freezeTime();

        $chat = pruneContextChat();
        $cron = ChatCron::factory()->forChat($chat)->cancelled()->create();
        $occurrence = ChatCronOccurrence::factory()->delivered()->create([
            'cron_id' => $cron->getKey(),
            'turn_id' => 'turn-prune-active-terminal',
            'dispatch_mode' => 'turn_started',
        ]);
        cronRunningTurn($cron->workspace, $chat, $cron->api_key_id, $occurrence->turn_id);
        insertPrunableContext($chat, now()->subDays(30));

        pruneChatContexts();

        expect(DB::table('chat_contexts')->where('chat_id', $chat->getKey())->exists())->toBeTrue()
            ->and(DB::table('chat_cron_guards')->where('protected_chat_id', $chat->getKey())->exists())->toBeFalse();
    });

    it('keeps prunable contexts for old delivered and failed receipts with close-requested open usage and no journal', function (string $status): void {
        $this->freezeTime();

        $chat = pruneContextChat();
        $cron = ChatCron::factory()->forChat($chat)->cancelled()->create();
        $executionKey = ApiKey::factory()->create(['project_id' => $cron->project_id]);
        $occurrence = ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'status' => $status,
            'execution_api_key_id' => $executionKey->getKey(),
            'turn_id' => 'turn-prune-close-request-'.$status,
            'dispatch_mode' => 'turn_injected',
        ]);
        cronRunningTurn($cron->workspace, $chat, $executionKey->getKey(), $occurrence->turn_id);
        DB::table('execution_turn_journal')
            ->where('turn_id', $occurrence->turn_id)
            ->where('api_key_id', $executionKey->getKey())
            ->delete();
        DB::table('ai_usage_scopes')
            ->where('origin_id', $occurrence->turn_id)
            ->where('api_key_id', $executionKey->getKey())
            ->update(['close_requested_at' => now()]);
        DB::table('chat_cron_occurrences')->where('id', $occurrence->getKey())->update(['updated_at' => now()->subDays(40)]);
        insertPrunableContext($chat, now()->subDays(30));

        pruneChatContexts();

        expect(DB::table('chat_contexts')->where('chat_id', $chat->getKey())->exists())->toBeTrue()
            ->and(DB::table('chat_cron_guards')->where('protected_chat_id', $chat->getKey())->exists())->toBeFalse()
            ->and(DB::table('execution_turn_journal')->where('turn_id', $occurrence->turn_id)->exists())->toBeFalse()
            ->and(DB::table('ai_usage_scopes')->where('origin_id', $occurrence->turn_id)->where('status', 'open')->value('close_requested_at'))->not->toBeNull();
    })->with(['delivered', 'failed']);

    it('keeps contexts that are still pending delivery targets or origins', function (): void {
        $this->freezeTime();

        $origin = pruneContextChat();
        $destination = Chat::factory()->create([
            'workspace_id' => $origin->workspace_id,
            'project_id' => $origin->project_id,
            'team_id' => $origin->team_id,
        ]);

        $cron = ChatCron::factory()->forChat($origin)->create([
            'status' => 'completed',
            'mode' => 'new_chat',
            'next_due_at' => null,
        ]);

        ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'scheduled_at' => now(),
            'status' => 'pending',
            'destination_chat_id' => $destination->getKey(),
        ]);

        insertPrunableContext($origin, now()->subDays(30));
        insertPrunableContext($destination, now()->subDays(30));

        pruneChatContexts();

        expect(DB::table('chat_contexts')->where('chat_id', $origin->getKey())->exists())->toBeTrue()
            ->and(DB::table('chat_contexts')->where('chat_id', $destination->getKey())->exists())->toBeTrue();
    });

    it('keeps fresh contexts and removes old unguarded ones', function (): void {
        $this->freezeTime();

        $fresh = pruneContextChat();
        $old = pruneContextChat();

        insertPrunableContext($fresh, now()->subDay());
        insertPrunableContext($old, now()->subDays(30));

        pruneChatContexts();

        expect(DB::table('chat_contexts')->where('chat_id', $fresh->getKey())->exists())->toBeTrue()
            ->and(DB::table('chat_contexts')->where('chat_id', $old->getKey())->exists())->toBeFalse();
    });

    it('uses legacy age pruning without cron joins and rechecks refreshed rows', function (): void {
        $this->freezeTime();
        config(['envai.chats.context_retention_days' => 14]);

        $old = pruneContextChat();
        $refreshed = pruneContextChat();
        $recent = pruneContextChat();

        insertPrunableContext($old, now()->subDays(30));
        insertPrunableContext($refreshed, now()->subDays(30));
        insertPrunableContext($recent, now()->subDay());
        mockPruneChatCronTableState([]);

        $queries = [];
        $refreshedDuringPrune = false;
        DB::listen(function (QueryExecuted $query) use (&$queries, &$refreshedDuringPrune, $refreshed): void {
            $sql = strtolower($query->sql);
            $queries[] = $sql;

            if (! $refreshedDuringPrune && str_starts_with($sql, 'select * from "chat_contexts"')) {
                $refreshedDuringPrune = true;
                DB::table('chat_contexts')
                    ->where('chat_id', $refreshed->getKey())
                    ->update(['updated_at' => now()]);
            }
        });

        pruneChatContexts();

        expect($refreshedDuringPrune)->toBeTrue()
            ->and(DB::table('chat_contexts')->where('chat_id', $old->getKey())->exists())->toBeFalse()
            ->and(DB::table('chat_contexts')->where('chat_id', $refreshed->getKey())->exists())->toBeTrue()
            ->and(DB::table('chat_contexts')->where('chat_id', $recent->getKey())->exists())->toBeTrue()
            ->and(implode("\n", $queries))->not->toContain('chat_cron');
    });

    it('does not prune contexts when only part of the cron schema is installed', function (): void {
        $this->freezeTime();

        $old = pruneContextChat();
        insertPrunableContext($old, now()->subDays(30));
        mockPruneChatCronTableState(['chat_crons']);

        $queries = [];
        DB::listen(function (QueryExecuted $query) use (&$queries): void {
            $queries[] = $query->sql;
        });

        pruneChatContexts();

        expect($queries)->toBeEmpty()
            ->and(DB::table('chat_contexts')->where('chat_id', $old->getKey())->exists())->toBeTrue();
    });
});
