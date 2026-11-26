<?php

declare(strict_types=1);

namespace App\Services\ChatCron;

use App\Models\ChatCron;
use App\Models\ChatCronOccurrence;
use App\Services\ChatCron\Enums\ChatCronMode;
use App\Services\ChatCron\Enums\ChatCronOccurrenceStatus;
use Carbon\CarbonInterface;
use Illuminate\Database\Query\Builder;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;

final class ChatCronTurnProtection
{
    private const JOURNAL_TERMINAL_STATUSES = ['completed', 'failed', 'cancelled'];

    public function protectsOccurrence(ChatCron $cron, ChatCronOccurrence $occurrence): bool
    {
        if (! $occurrence->status->isTerminal()) {
            return false;
        }

        $targetChatId = $this->targetChatId($cron, $occurrence);

        if ($targetChatId === null
            || $occurrence->turn_id === null
            || $occurrence->execution_api_key_id === null
            || ! $this->hasTargetChatScope($cron, $targetChatId)) {
            return false;
        }

        $journal = $this->matchingJournal($cron, $occurrence, $targetChatId);

        if ($journal !== null) {
            return $journal->status === 'running'
                || ! in_array($journal->status, self::JOURNAL_TERMINAL_STATUSES, true);
        }

        $usage = $this->matchingUsageScope($cron, $occurrence, $targetChatId);

        if ($usage !== null) {
            if ($usage->status === 'open') {
                return true;
            }

            return ! in_array($usage->status, ['open', 'closed'], true);
        }

        $graceSeconds = max(0, (int) config('envai.crons.admission_grace_seconds', 300));
        $cutoff = now()->subSeconds($graceSeconds);

        return $occurrence->updated_at === null || $occurrence->updated_at->greaterThanOrEqualTo($cutoff);
    }

    public function protectedChatIds(array $chatIds): array
    {
        $chatIds = array_values(array_unique(array_filter($chatIds, 'is_string')));

        if ($chatIds === []) {
            return [];
        }

        $originCronIds = DB::table('chat_crons')
            ->whereIn('origin_chat_id', $chatIds)
            ->pluck('id');

        $occurrences = ChatCronOccurrence::query()
            ->whereIn('status', [
                ChatCronOccurrenceStatus::Delivered->value,
                ChatCronOccurrenceStatus::Failed->value,
                ChatCronOccurrenceStatus::Cancelled->value,
            ])
            ->where(function ($query) use ($originCronIds, $chatIds): void {
                $query->whereIn('cron_id', $originCronIds->all())
                    ->orWhereIn('destination_chat_id', $chatIds);
            })
            ->get();

        if ($occurrences->isEmpty()) {
            return [];
        }

        $crons = ChatCron::query()
            ->whereIn('id', $occurrences->pluck('cron_id')->unique()->all())
            ->get()
            ->keyBy(fn (ChatCron $cron): string => (string) $cron->getKey());
        $protected = [];

        foreach ($occurrences as $occurrence) {
            $cron = $crons->get((string) $occurrence->cron_id);

            if ($cron === null || ! $this->protectsOccurrence($cron, $occurrence)) {
                continue;
            }

            foreach ([$cron->origin_chat_id, $occurrence->destination_chat_id] as $chatId) {
                if (is_string($chatId) && in_array($chatId, $chatIds, true)) {
                    $protected[$chatId] = true;
                }
            }
        }

        return array_keys($protected);
    }

    public function releasableGuardChatIds(int $limit): Collection
    {
        $limit = max(1, $limit);
        $cutoff = now()->subSeconds(max(0, (int) config('envai.crons.admission_grace_seconds', 300)));
        $terminalStatuses = array_map(
            static fn (ChatCronOccurrenceStatus $status): string => $status->value,
            [
                ChatCronOccurrenceStatus::Delivered,
                ChatCronOccurrenceStatus::Failed,
                ChatCronOccurrenceStatus::Cancelled,
            ],
        );
        $nonTerminalStatuses = ChatCronOccurrenceStatus::nonTerminalValues();

        return DB::table('chat_cron_guards as guard')
            ->join('chat_crons as cron', 'cron.id', '=', 'guard.cron_id')
            ->where(function (Builder $query): void {
                $query->whereColumn('guard.protected_chat_id', '!=', 'cron.origin_chat_id')
                    ->orWhere('cron.status', '!=', 'active');
            })
            ->whereNotExists(function (Builder $query) use ($nonTerminalStatuses): void {
                $query->selectRaw('1')
                    ->from('chat_cron_occurrences as pending_occurrence')
                    ->whereColumn('pending_occurrence.cron_id', 'cron.id')
                    ->whereIn('pending_occurrence.status', $nonTerminalStatuses)
                    ->where(function (Builder $linked): void {
                        $linked->whereColumn('guard.protected_chat_id', 'cron.origin_chat_id')
                            ->orWhereColumn('guard.protected_chat_id', 'pending_occurrence.destination_chat_id');
                    });
            })
            ->whereExists(function (Builder $query) use ($cutoff, $terminalStatuses): void {
                $query->selectRaw('1')
                    ->from('chat_cron_occurrences as eligible_occurrence')
                    ->whereColumn('eligible_occurrence.cron_id', 'cron.id')
                    ->whereIn('eligible_occurrence.status', $terminalStatuses)
                    ->where(function (Builder $linked): void {
                        $linked->whereColumn('guard.protected_chat_id', 'cron.origin_chat_id')
                            ->orWhereColumn('guard.protected_chat_id', 'eligible_occurrence.destination_chat_id');
                    })
                    ->where(function (Builder $proof) use ($cutoff): void {
                        $proof->whereNull('eligible_occurrence.turn_id')
                            ->orWhere(function (Builder $terminalJournal): void {
                                $this->applyTurnScopeQuery($terminalJournal, 'eligible_occurrence', 'cron');
                                $terminalJournal->whereExists(fn (Builder $journal): Builder => $this->matchingJournalQuery($journal, 'eligible_occurrence', 'cron')
                                    ->whereIn('turn_journal.status', self::JOURNAL_TERMINAL_STATUSES));
                            })
                            ->orWhere(function (Builder $missing) use ($cutoff): void {
                                $missing->where('eligible_occurrence.updated_at', '<', $cutoff)
                                    ->whereNotExists(fn (Builder $journal): Builder => $this->matchingJournalQuery($journal, 'eligible_occurrence', 'cron'))
                                    ->whereNotExists(fn (Builder $usage): Builder => $this->openUsageScopeQuery($usage, 'eligible_occurrence', 'cron'));
                            });
                    });
            })
            ->whereNotExists(function (Builder $query) use ($cutoff, $terminalStatuses): void {
                $query->selectRaw('1')
                    ->from('chat_cron_occurrences as active_occurrence')
                    ->whereColumn('active_occurrence.cron_id', 'cron.id')
                    ->whereIn('active_occurrence.status', $terminalStatuses)
                    ->where(function (Builder $linked): void {
                        $linked->whereColumn('guard.protected_chat_id', 'cron.origin_chat_id')
                            ->orWhereColumn('guard.protected_chat_id', 'active_occurrence.destination_chat_id');
                    });
                $this->applyActiveTurnProofQuery($query, 'active_occurrence', 'cron', $cutoff);
            })
            ->select('guard.protected_chat_id')
            ->distinct()
            ->orderBy('guard.protected_chat_id')
            ->limit($limit)
            ->pluck('guard.protected_chat_id');
    }

    public function prunableTerminalOccurrenceIds(CarbonInterface $cutoff, int $limit): Collection
    {
        $terminalStatuses = array_map(
            static fn (ChatCronOccurrenceStatus $status): string => $status->value,
            [
                ChatCronOccurrenceStatus::Delivered,
                ChatCronOccurrenceStatus::Failed,
                ChatCronOccurrenceStatus::Cancelled,
            ],
        );

        return DB::table('chat_cron_occurrences as occurrence')
            ->join('chat_crons as cron', 'cron.id', '=', 'occurrence.cron_id')
            ->whereIn('occurrence.status', $terminalStatuses)
            ->where('occurrence.updated_at', '<', $cutoff)
            ->whereNotExists(function (Builder $query) use ($cutoff): void {
                $query->selectRaw('1')
                    ->from('chat_cron_occurrences as active_occurrence')
                    ->whereColumn('active_occurrence.id', 'occurrence.id');
                $this->applyActiveTurnProofQuery($query, 'active_occurrence', 'cron', $cutoff);
            })
            ->orderBy('occurrence.id')
            ->limit($limit)
            ->pluck('occurrence.id');
    }

    private function targetChatId(ChatCron $cron, ChatCronOccurrence $occurrence): ?string
    {
        if ((string) $cron->project_id !== (string) $occurrence->project_id
            || (string) $cron->api_key_id !== (string) $occurrence->api_key_id) {
            return null;
        }

        return match (ChatCronOccurrenceSettings::targetMode($occurrence)) {
            ChatCronMode::SameChat => $occurrence->destination_chat_id === null
                ? (string) $cron->origin_chat_id
                : null,
            ChatCronMode::NewChat => is_string($occurrence->destination_chat_id)
                ? $occurrence->destination_chat_id
                : null,
        };
    }

    private function applyActiveTurnProofQuery(Builder $query, string $occurrenceAlias, string $cronAlias, CarbonInterface $cutoff): void
    {
        $query->where(function (Builder $proof) use ($cutoff, $occurrenceAlias, $cronAlias): void {
            $proof->where(function (Builder $runningJournal) use ($occurrenceAlias, $cronAlias): void {
                $this->applyTurnScopeQuery($runningJournal, $occurrenceAlias, $cronAlias);
                $runningJournal->whereExists(fn (Builder $journal): Builder => $this->matchingJournalQuery($journal, $occurrenceAlias, $cronAlias)
                    ->where('turn_journal.status', 'running'));
            })
                ->orWhere(function (Builder $missingUsage) use ($occurrenceAlias, $cronAlias): void {
                    $this->applyTurnScopeQuery($missingUsage, $occurrenceAlias, $cronAlias);
                    $missingUsage->whereNotExists(fn (Builder $journal): Builder => $this->matchingJournalQuery($journal, $occurrenceAlias, $cronAlias))
                        ->whereExists(fn (Builder $usage): Builder => $this->openUsageScopeQuery($usage, $occurrenceAlias, $cronAlias));
                })
                ->orWhere(function (Builder $ambiguousUsage) use ($occurrenceAlias, $cronAlias): void {
                    $this->applyTurnScopeQuery($ambiguousUsage, $occurrenceAlias, $cronAlias);
                    $ambiguousUsage->whereNotExists(fn (Builder $journal): Builder => $this->matchingJournalQuery($journal, $occurrenceAlias, $cronAlias))
                        ->whereExists(function (Builder $usage) use ($occurrenceAlias, $cronAlias): void {
                            $this->matchingUsageScopeQuery($usage, $occurrenceAlias, $cronAlias)
                                ->whereNotIn('turn_usage_scope.status', ['open', 'closed']);
                        });
                })
                ->orWhere(function (Builder $grace) use ($cutoff, $occurrenceAlias, $cronAlias): void {
                    $this->applyTurnScopeQuery($grace, $occurrenceAlias, $cronAlias);
                    $grace->where($occurrenceAlias.'.updated_at', '>=', $cutoff)
                        ->whereNotExists(fn (Builder $journal): Builder => $this->matchingJournalQuery($journal, $occurrenceAlias, $cronAlias))
                        ->whereNotExists(fn (Builder $usage): Builder => $this->openUsageScopeQuery($usage, $occurrenceAlias, $cronAlias));
                });
        });
    }

    private function hasTargetChatScope(ChatCron $cron, string $chatId): bool
    {
        return DB::table('chats')
            ->where('id', $chatId)
            ->where('project_id', $cron->project_id)
            ->where('workspace_id', $cron->workspace_id)
            ->where('team_id', $cron->team_id)
            ->exists();
    }

    private function matchingJournal(ChatCron $cron, ChatCronOccurrence $occurrence, string $chatId): ?object
    {
        return DB::table('execution_turn_journal')
            ->where('turn_id', $occurrence->turn_id)
            ->where('project_id', $cron->project_id)
            ->where('api_key_id', $occurrence->execution_api_key_id)
            ->where('workspace_id', $cron->workspace_id)
            ->where('chat_id', $chatId)
            ->where('team_id', $cron->team_id)
            ->first(['status']);
    }

    private function matchingUsageScope(ChatCron $cron, ChatCronOccurrence $occurrence, string $chatId): ?object
    {
        return DB::table('ai_usage_scopes')
            ->where('origin_type', 'turn')
            ->where('origin_id', $occurrence->turn_id)
            ->where('project_id', $cron->project_id)
            ->where('api_key_id', $occurrence->execution_api_key_id)
            ->where('workspace_id', $cron->workspace_id)
            ->where('chat_id', $chatId)
            ->first(['status']);
    }

    private function applyTurnScopeQuery(Builder $query, string $occurrenceAlias, string $cronAlias): void
    {
        $query->whereColumn($occurrenceAlias.'.project_id', $cronAlias.'.project_id')
            ->whereColumn($occurrenceAlias.'.api_key_id', $cronAlias.'.api_key_id')
            ->whereNotNull($occurrenceAlias.'.turn_id')
            ->whereNotNull($occurrenceAlias.'.execution_api_key_id')
            ->where(function (Builder $mode) use ($occurrenceAlias): void {
                $mode->where(function (Builder $newChat) use ($occurrenceAlias): void {
                    $newChat->where($occurrenceAlias.'.settings->target_mode', ChatCronMode::NewChat->value)
                        ->whereNotNull($occurrenceAlias.'.destination_chat_id');
                })->orWhere(function (Builder $sameChat) use ($occurrenceAlias): void {
                    $sameChat->where($occurrenceAlias.'.settings->target_mode', ChatCronMode::SameChat->value)
                        ->whereNull($occurrenceAlias.'.destination_chat_id');
                });
            })
            ->whereExists(function (Builder $chat) use ($occurrenceAlias, $cronAlias): void {
                $chat->selectRaw('1')
                    ->from('chats as turn_chat')
                    ->whereRaw('turn_chat.id = COALESCE('.$occurrenceAlias.'.destination_chat_id, '.$cronAlias.'.origin_chat_id)')
                    ->whereColumn('turn_chat.project_id', $cronAlias.'.project_id')
                    ->whereColumn('turn_chat.workspace_id', $cronAlias.'.workspace_id')
                    ->whereColumn('turn_chat.team_id', $cronAlias.'.team_id');
            });
    }

    private function matchingJournalQuery(Builder $query, string $occurrenceAlias, string $cronAlias): Builder
    {
        return $query->selectRaw('1')
            ->from('execution_turn_journal as turn_journal')
            ->whereColumn('turn_journal.turn_id', $occurrenceAlias.'.turn_id')
            ->whereColumn('turn_journal.project_id', $cronAlias.'.project_id')
            ->whereColumn('turn_journal.api_key_id', $occurrenceAlias.'.execution_api_key_id')
            ->whereColumn('turn_journal.workspace_id', $cronAlias.'.workspace_id')
            ->whereRaw('turn_journal.chat_id = COALESCE('.$occurrenceAlias.'.destination_chat_id, '.$cronAlias.'.origin_chat_id)')
            ->whereColumn('turn_journal.team_id', $cronAlias.'.team_id');
    }

    private function openUsageScopeQuery(Builder $query, string $occurrenceAlias, string $cronAlias): Builder
    {
        return $this->matchingUsageScopeQuery($query, $occurrenceAlias, $cronAlias)
            ->where('turn_usage_scope.status', 'open');
    }

    private function matchingUsageScopeQuery(Builder $query, string $occurrenceAlias, string $cronAlias): Builder
    {
        return $query->selectRaw('1')
            ->from('ai_usage_scopes as turn_usage_scope')
            ->where('turn_usage_scope.origin_type', 'turn')
            ->whereColumn('turn_usage_scope.origin_id', $occurrenceAlias.'.turn_id')
            ->whereColumn('turn_usage_scope.project_id', $cronAlias.'.project_id')
            ->whereColumn('turn_usage_scope.api_key_id', $occurrenceAlias.'.execution_api_key_id')
            ->whereColumn('turn_usage_scope.workspace_id', $cronAlias.'.workspace_id')
            ->whereRaw('turn_usage_scope.chat_id = COALESCE('.$occurrenceAlias.'.destination_chat_id, '.$cronAlias.'.origin_chat_id)');
    }
}
