<?php

declare(strict_types=1);

namespace App\Services\ChatCron;

use App\Exceptions\CronApiException;
use App\Models\ChatCron;
use App\Models\ChatCronOccurrence;
use Illuminate\Support\Facades\DB;

final class ChatCronLocking
{
    public function lockCron(
        string $cronId,
        array $additionalChatIds = [],
        ?callable $refreshAdditionalChatIds = null,
    ): ?ChatCron {
        $reference = DB::table('chat_crons')
            ->where('id', $cronId)
            ->first(['id', 'workspace_id', 'origin_chat_id']);

        if ($reference === null || ! $this->lockWorkspace((string) $reference->workspace_id)) {
            return null;
        }

        if ($refreshAdditionalChatIds !== null) {
            $additionalChatIds = [...$additionalChatIds, ...$refreshAdditionalChatIds()];
        }

        if (! $this->lockChats([(string) $reference->origin_chat_id, ...$additionalChatIds])) {
            return null;
        }

        $cron = ChatCron::query()->whereKey($cronId)->lockForUpdate()->first();

        if ($cron !== null && ($cron->workspace_id !== $reference->workspace_id || $cron->origin_chat_id !== $reference->origin_chat_id)) {
            throw CronApiException::conflict('cron_scope_changed');
        }

        return $cron;
    }

    public function lockOccurrence(string $occurrenceId): array
    {
        return $this->lockOccurrenceScope($occurrenceId, null);
    }

    public function lockOccurrenceForResolution(string $occurrenceId, callable $prepareDestination): array
    {
        return $this->lockOccurrenceScope($occurrenceId, $prepareDestination);
    }

    public function lockWorkspace(string $workspaceId): bool
    {
        return DB::table('workspaces')
            ->where('id', $workspaceId)
            ->lockForUpdate()
            ->first(['id']) !== null;
    }

    public function lockChats(array $chatIds): bool
    {
        $chatIds = array_values(array_unique(array_filter($chatIds, 'is_string')));
        sort($chatIds, SORT_STRING);

        if ($chatIds === []) {
            return true;
        }

        $lockedIds = DB::table('chats')
            ->whereIn('id', $chatIds)
            ->orderBy('id')
            ->lockForUpdate()
            ->pluck('id')
            ->all();

        return count($lockedIds) === count($chatIds);
    }

    private function lockOccurrenceScope(string $occurrenceId, ?callable $prepareDestination): array
    {
        $reference = DB::table('chat_cron_occurrences')
            ->where('id', $occurrenceId)
            ->first(['cron_id']);

        if ($reference === null) {
            return [null, null, null];
        }

        $cronReference = DB::table('chat_crons')
            ->where('id', $reference->cron_id)
            ->first(['id', 'workspace_id', 'origin_chat_id']);

        if ($cronReference === null || ! $this->lockWorkspace((string) $cronReference->workspace_id)) {
            return [null, null, null];
        }

        $freshReference = DB::table('chat_cron_occurrences')
            ->where('id', $occurrenceId)
            ->first(['cron_id', 'destination_chat_id']);

        if ($freshReference === null) {
            return [null, null, null];
        }

        if ($freshReference->cron_id !== $cronReference->id) {
            throw CronApiException::conflict('occurrence_scope_changed');
        }

        if (! $this->lockChats([(string) $cronReference->origin_chat_id])) {
            return [null, null, null];
        }

        $occurrenceBeforeLocks = ChatCronOccurrence::query()->whereKey($occurrenceId)->first();
        $cronBeforeLocks = ChatCron::query()->whereKey($cronReference->id)->first();

        if ($occurrenceBeforeLocks === null || $cronBeforeLocks === null) {
            return [null, null, null];
        }

        $preparedDestination = $prepareDestination === null
            ? $freshReference->destination_chat_id
            : $prepareDestination($cronBeforeLocks, $occurrenceBeforeLocks);

        $chatIds = [(string) $cronReference->origin_chat_id];

        foreach ([$freshReference->destination_chat_id, $preparedDestination] as $chatId) {
            if (is_string($chatId)) {
                $chatIds[] = $chatId;
            }
        }

        if (! $this->lockChats($chatIds)) {
            return [null, null, null];
        }

        $cron = ChatCron::query()->whereKey($cronReference->id)->lockForUpdate()->first();
        $occurrence = ChatCronOccurrence::query()->whereKey($occurrenceId)->lockForUpdate()->first();

        if ($cron === null || $occurrence === null) {
            return [null, null, null];
        }

        if ($cron->workspace_id !== $cronReference->workspace_id
            || $cron->origin_chat_id !== $cronReference->origin_chat_id
            || $occurrence->cron_id !== $cron->getKey()
            || $occurrence->destination_chat_id !== $freshReference->destination_chat_id) {
            throw CronApiException::conflict('occurrence_scope_changed');
        }

        return [$cron, $occurrence, $preparedDestination];
    }
}
