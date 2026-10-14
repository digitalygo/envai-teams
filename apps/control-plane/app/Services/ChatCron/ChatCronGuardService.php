<?php

declare(strict_types=1);

namespace App\Services\ChatCron;

use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\ChatCronGuard;
use App\Models\ChatCronOccurrence;
use App\Services\ChatCron\Enums\ChatCronOccurrenceStatus;
use App\Services\ChatCron\Enums\ChatCronStatus;
use Illuminate\Support\Facades\DB;
use InvalidArgumentException;

final class ChatCronGuardService
{
    public function __construct(
        private readonly ChatCronLocking $locking,
    ) {}

    public function protect(ChatCron $cron, ?string $protectedChatId = null): ChatCronGuard
    {
        return DB::transaction(function () use ($cron, $protectedChatId): ChatCronGuard {
            $chatId = $protectedChatId ?? $cron->origin_chat_id;
            $locked = $this->locking->lockCron($cron->getKey(), [$chatId]);

            if ($locked === null) {
                throw new InvalidArgumentException('The cron cannot protect a chat because it no longer exists.');
            }

            return $this->protectLocked($locked, $chatId);
        });
    }

    public function protectLocked(ChatCron $cron, string $protectedChatId): ChatCronGuard
    {
        if (! $this->isProtectableChat($cron, $protectedChatId)) {
            throw new InvalidArgumentException('The requested chat cannot be protected by this cron.');
        }

        return ChatCronGuard::query()->firstOrCreate([
            'cron_id' => $cron->getKey(),
            'protected_chat_id' => $protectedChatId,
        ]);
    }

    public function release(ChatCron $cron): int
    {
        return DB::transaction(function () use ($cron): int {
            $locked = $this->locking->lockCron($cron->getKey());

            if ($locked === null) {
                return 0;
            }

            ChatCronOccurrence::query()
                ->where('cron_id', $locked->getKey())
                ->orderBy('id')
                ->lockForUpdate()
                ->get(['id']);

            $guards = ChatCronGuard::query()
                ->where('cron_id', $locked->getKey())
                ->orderBy('id')
                ->lockForUpdate()
                ->get();

            $releasable = $guards
                ->filter(fn (ChatCronGuard $guard): bool => ! $this->blocksRelease($locked, $guard->protected_chat_id))
                ->modelKeys();

            if ($releasable === []) {
                return 0;
            }

            ChatCronGuard::query()->whereIn('id', $releasable)->delete();

            return count($releasable);
        });
    }

    public function releaseForChat(string $chatId): int
    {
        return DB::transaction(function () use ($chatId): int {
            $cronIds = ChatCronGuard::query()
                ->where('protected_chat_id', $chatId)
                ->orderBy('cron_id')
                ->pluck('cron_id')
                ->unique()
                ->values();

            if ($cronIds->isEmpty()) {
                return 0;
            }

            $references = DB::table('chat_crons')
                ->whereIn('id', $cronIds->all())
                ->orderBy('id')
                ->get(['id', 'workspace_id', 'origin_chat_id']);

            if ($references->isEmpty()) {
                return 0;
            }

            $workspaceIds = $references->pluck('workspace_id')->unique()->sort()->values();

            foreach ($workspaceIds as $workspaceId) {
                if (! $this->locking->lockWorkspace((string) $workspaceId)) {
                    return 0;
                }
            }

            $chatIds = $references->pluck('origin_chat_id')->push($chatId)->unique()->all();

            if (! $this->locking->lockChats($chatIds)) {
                return 0;
            }

            $crons = ChatCron::query()
                ->whereIn('id', $cronIds->all())
                ->orderBy('id')
                ->lockForUpdate()
                ->get()
                ->keyBy(static fn (ChatCron $cron): string => $cron->getKey());

            if ($crons->isEmpty()) {
                return 0;
            }

            ChatCronOccurrence::query()
                ->whereIn('cron_id', $crons->keys()->all())
                ->orderBy('id')
                ->lockForUpdate()
                ->get(['id']);

            $guards = ChatCronGuard::query()
                ->where('protected_chat_id', $chatId)
                ->whereIn('cron_id', $crons->keys()->all())
                ->orderBy('id')
                ->lockForUpdate()
                ->get();

            $released = 0;

            foreach ($guards as $guard) {
                $cron = $crons->get($guard->cron_id);

                if ($cron === null || $this->blocksRelease($cron, $chatId)) {
                    continue;
                }

                $guard->delete();
                $released++;
            }

            return $released;
        });
    }

    public function isProtected(string $chatId): bool
    {
        return ChatCronGuard::query()->where('protected_chat_id', $chatId)->exists();
    }

    private function isProtectableChat(ChatCron $cron, string $chatId): bool
    {
        if ($chatId === $cron->origin_chat_id) {
            return true;
        }

        $isOccurrenceDestination = ChatCronOccurrence::query()
            ->where('cron_id', $cron->getKey())
            ->where('destination_chat_id', $chatId)
            ->exists();

        if (! $isOccurrenceDestination) {
            return false;
        }

        return Chat::query()
            ->whereKey($chatId)
            ->where('workspace_id', $cron->workspace_id)
            ->where('user_id', $cron->user_id)
            ->exists();
    }

    private function blocksRelease(ChatCron $cron, string $protectedChatId): bool
    {
        if ($protectedChatId === $cron->origin_chat_id) {
            return $cron->status === ChatCronStatus::Active
                || $this->hasNonTerminalOccurrence($cron);
        }

        return $this->hasNonTerminalOccurrence($cron, $protectedChatId);
    }

    private function hasNonTerminalOccurrence(ChatCron $cron, ?string $destinationChatId = null): bool
    {
        return ChatCronOccurrence::query()
            ->where('cron_id', $cron->getKey())
            ->whereIn('status', ChatCronOccurrenceStatus::nonTerminalValues())
            ->when($destinationChatId !== null, fn ($query) => $query->where('destination_chat_id', $destinationChatId))
            ->exists();
    }
}
