<?php

declare(strict_types=1);

namespace App\Jobs;

use App\Services\ChatCron\ChatCronTurnProtection;
use App\Services\ChatCron\Enums\ChatCronOccurrenceStatus;
use App\Services\ChatCron\Enums\ChatCronStatus;
use Illuminate\Bus\Queueable;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Bus\Dispatchable;
use Illuminate\Queue\InteractsWithQueue;
use Illuminate\Queue\SerializesModels;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Log;
use Illuminate\Support\Facades\Schema;

final class PruneChatContexts implements ShouldQueue
{
    use Dispatchable, InteractsWithQueue, Queueable, SerializesModels;

    private const CHUNK_SIZE = 500;

    private const CRON_TABLES = ['chat_crons', 'chat_cron_occurrences', 'chat_cron_guards'];

    public function handle(): void
    {
        $tablesPresent = array_map(static fn (string $table): bool => Schema::hasTable($table), self::CRON_TABLES);

        if (in_array(true, $tablesPresent, true) && in_array(false, $tablesPresent, true)) {
            return;
        }

        $cronTablesPresent = in_array(true, $tablesPresent, true);
        $cutoff = now()->subDays((int) config('envai.chats.context_retention_days'));
        $deleted = 0;

        DB::table('chat_contexts')
            ->where('updated_at', '<', $cutoff)
            ->chunkById(self::CHUNK_SIZE, function (Collection $rows) use (&$deleted, $cutoff, $cronTablesPresent): void {
                $chatIds = $rows->pluck('chat_id')->all();

                $deleted += DB::transaction(function () use ($chatIds, $cutoff, $cronTablesPresent): int {
                    $workspaceIds = DB::table('chats')
                        ->whereIn('id', $chatIds)
                        ->distinct()
                        ->orderBy('workspace_id')
                        ->pluck('workspace_id')
                        ->all();

                    DB::table('workspaces')
                        ->whereIn('id', $workspaceIds)
                        ->orderBy('id')
                        ->lockForUpdate()
                        ->get(['id']);

                    $locked = DB::table('chats')
                        ->whereIn('id', $chatIds)
                        ->orderBy('id')
                        ->lockForUpdate()
                        ->pluck('id')
                        ->all();

                    if ($locked === []) {
                        return 0;
                    }

                    $turnProtectedChatIds = $cronTablesPresent
                        ? app(ChatCronTurnProtection::class)->protectedChatIds($locked)
                        : [];
                    $contexts = DB::table('chat_contexts')
                        ->whereIn('chat_id', $locked)
                        ->where('updated_at', '<', $cutoff)
                        ->when($turnProtectedChatIds !== [], fn ($query) => $query->whereNotIn('chat_id', $turnProtectedChatIds));

                    if ($cronTablesPresent) {
                        $nonTerminal = ChatCronOccurrenceStatus::nonTerminalValues();

                        $contexts
                            ->whereNotExists(function ($query): void {
                                $query->selectRaw('1')
                                    ->from('chat_cron_guards')
                                    ->whereColumn('chat_cron_guards.protected_chat_id', 'chat_contexts.chat_id');
                            })
                            ->whereNotExists(function ($query): void {
                                $query->selectRaw('1')
                                    ->from('chat_crons')
                                    ->whereColumn('chat_crons.origin_chat_id', 'chat_contexts.chat_id')
                                    ->where('chat_crons.status', ChatCronStatus::Active->value);
                            })
                            ->whereNotExists(function ($query) use ($nonTerminal): void {
                                $query->selectRaw('1')
                                    ->from('chat_cron_occurrences')
                                    ->whereColumn('chat_cron_occurrences.destination_chat_id', 'chat_contexts.chat_id')
                                    ->whereIn('chat_cron_occurrences.status', $nonTerminal);
                            })
                            ->whereNotExists(function ($query) use ($nonTerminal): void {
                                $query->selectRaw('1')
                                    ->from('chat_cron_occurrences')
                                    ->join('chat_crons', 'chat_crons.id', '=', 'chat_cron_occurrences.cron_id')
                                    ->whereColumn('chat_crons.origin_chat_id', 'chat_contexts.chat_id')
                                    ->whereIn('chat_cron_occurrences.status', $nonTerminal);
                            });
                    }

                    return $contexts->delete();
                });
            }, 'chat_id');

        if ($deleted > 0) {
            Log::info('Pruned chat contexts past the retention window.', [
                'deleted' => $deleted,
                'cutoff' => $cutoff->toDateTimeString(),
            ]);
        }
    }
}
