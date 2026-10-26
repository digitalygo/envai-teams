<?php

declare(strict_types=1);

namespace App\Services\ChatCron;

use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\ChatCronGuard;
use App\Models\ChatCronOccurrence;
use App\Services\ChatCron\Enums\ChatCronOccurrenceStatus;
use App\Services\ChatCron\Enums\ChatCronStatus;
use Illuminate\Database\Eloquent\Collection as EloquentCollection;
use Illuminate\Support\Facades\DB;
use InvalidArgumentException;
use Symfony\Component\HttpKernel\Exception\HttpException;

final class ChatCronGuardService
{
    public function __construct(
        private readonly ChatCronLocking $locking,
        private readonly ChatCronTurnProtection $turnProtection,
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

            $crons = new EloquentCollection;

            foreach ($cronIds as $cronId) {
                $cron = $this->locking->lockCron((string) $cronId, [$chatId]);

                if ($cron !== null) {
                    $crons->put($cron->getKey(), $cron);
                }
            }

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

    public function assertDeletableChats(array $chatIds): void
    {
        $chatIds = array_values(array_unique(array_filter($chatIds, 'is_string')));
        sort($chatIds, SORT_STRING);

        if ($chatIds === []) {
            return;
        }

        $chatsByProject = Chat::withTrashed()
            ->whereIn('id', $chatIds)
            ->orderBy('project_id')
            ->orderBy('id')
            ->get(['id', 'project_id'])
            ->groupBy('project_id');
        $nonTerminal = ChatCronOccurrenceStatus::nonTerminalValues();

        foreach ($chatsByProject as $projectId => $projectChats) {
            $projectChatIds = $projectChats->pluck('id')->all();
            $cronIds = DB::table('chat_crons')
                ->where('project_id', $projectId)
                ->whereIn('origin_chat_id', $projectChatIds)
                ->pluck('id')
                ->merge(DB::table('chat_cron_occurrences')
                    ->where('project_id', $projectId)
                    ->whereIn('destination_chat_id', $projectChatIds)
                    ->pluck('cron_id'))
                ->unique()
                ->sort()
                ->values();

            if ($cronIds->isEmpty()) {
                continue;
            }

            $crons = ChatCron::query()
                ->where('project_id', $projectId)
                ->whereIn('id', $cronIds->all())
                ->orderBy('id')
                ->lockForUpdate()
                ->get();
            $occurrences = ChatCronOccurrence::query()
                ->where('project_id', $projectId)
                ->where(function ($query) use ($cronIds, $projectChatIds): void {
                    $query->whereIn('cron_id', $cronIds->all())
                        ->orWhereIn('destination_chat_id', $projectChatIds);
                })
                ->orderBy('id')
                ->lockForUpdate()
                ->get();
            $hasGuard = ChatCronGuard::query()
                ->whereIn('cron_id', $cronIds->all())
                ->whereIn('protected_chat_id', $projectChatIds)
                ->exists();
            $activeOrigin = $crons->contains(fn (ChatCron $cron): bool => in_array($cron->origin_chat_id, $projectChatIds, true)
                && $cron->status === ChatCronStatus::Active);
            $hasNonTerminalOccurrence = $occurrences->contains(function (ChatCronOccurrence $occurrence) use ($nonTerminal, $projectChatIds, $crons): bool {
                if (! in_array($occurrence->status->value, $nonTerminal, true)) {
                    return false;
                }

                if (in_array($occurrence->destination_chat_id, $projectChatIds, true)) {
                    return true;
                }

                $cron = $crons->firstWhere('id', $occurrence->cron_id);

                return $cron !== null && in_array($cron->origin_chat_id, $projectChatIds, true);
            });
            $hasActiveTurn = $occurrences->contains(function (ChatCronOccurrence $occurrence) use ($nonTerminal, $projectChatIds, $crons): bool {
                if (in_array($occurrence->status->value, $nonTerminal, true)) {
                    return false;
                }

                $cron = $crons->firstWhere('id', $occurrence->cron_id);

                if ($cron === null
                    || (! in_array($cron->origin_chat_id, $projectChatIds, true)
                        && ! in_array($occurrence->destination_chat_id, $projectChatIds, true))) {
                    return false;
                }

                return $this->turnProtection->protectsOccurrence($cron, $occurrence);
            });

            if ($hasGuard || $activeOrigin || $hasNonTerminalOccurrence || $hasActiveTurn) {
                throw new HttpException(409, 'The chat is protected by an active chat cron.');
            }
        }
    }

    public function isProtected(string $chatId): bool
    {
        return ChatCronGuard::query()->where('protected_chat_id', $chatId)->exists();
    }

    public function releaseTerminalBatch(int $limit): int
    {
        $released = 0;

        foreach ($this->turnProtection->releasableGuardChatIds($limit) as $chatId) {
            $released += $this->releaseForChat((string) $chatId);
        }

        return $released;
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
            ->where('project_id', $cron->project_id)
            ->where('workspace_id', $cron->workspace_id)
            ->exists();
    }

    private function blocksRelease(ChatCron $cron, string $protectedChatId): bool
    {
        if ($protectedChatId === $cron->origin_chat_id) {
            if ($cron->status === ChatCronStatus::Active || $this->hasNonTerminalOccurrence($cron)) {
                return true;
            }
        } elseif ($this->hasNonTerminalOccurrence($cron, $protectedChatId)) {
            return true;
        }

        $occurrences = ChatCronOccurrence::query()
            ->where('cron_id', $cron->getKey())
            ->whereIn('status', [
                ChatCronOccurrenceStatus::Delivered->value,
                ChatCronOccurrenceStatus::Failed->value,
                ChatCronOccurrenceStatus::Cancelled->value,
            ])
            ->when($protectedChatId !== $cron->origin_chat_id, fn ($query) => $query->where('destination_chat_id', $protectedChatId))
            ->get();

        foreach ($occurrences as $occurrence) {
            if ($this->turnProtection->protectsOccurrence($cron, $occurrence)) {
                return true;
            }
        }

        return false;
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
