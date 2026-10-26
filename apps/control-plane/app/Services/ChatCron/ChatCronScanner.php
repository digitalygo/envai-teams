<?php

declare(strict_types=1);

namespace App\Services\ChatCron;

use App\Jobs\ChatCron\DeliverChatCronOccurrence;
use App\Models\ChatCron;
use App\Models\ChatCronOccurrence;
use App\Services\ChatCron\Enums\ChatCronOccurrenceStatus;
use App\Services\ChatCron\Enums\ChatCronStatus;
use Illuminate\Support\Facades\DB;

final class ChatCronScanner
{
    public function __construct(
        private readonly ChatCronGuardService $guards,
        private readonly ChatCronOccurrenceTerminator $terminator,
        private readonly ChatCronLocking $locking,
        private readonly ChatCronTurnProtection $turnProtection,
    ) {}

    public function scan(): void
    {
        $this->recoverStaleDispatches();
        $this->reconcileUnconfirmedAdmissions();
        $this->materializeDueCrons();
        $this->dispatchPendingOccurrences();
        $this->guards->releaseTerminalBatch((int) config('envai.crons.dispatch_batch_size'));
        $this->pruneTerminalMetadata();
    }

    private function materializeDueCrons(): void
    {
        $cronIds = ChatCron::query()
            ->where('status', ChatCronStatus::Active->value)
            ->whereNotNull('next_due_at')
            ->where('next_due_at', '<=', now())
            ->orderBy('next_due_at')
            ->orderBy('id')
            ->limit((int) config('envai.crons.scan_batch_size'))
            ->pluck('id');

        foreach ($cronIds as $cronId) {
            $releaseOriginGuard = DB::transaction(function () use ($cronId): ?string {
                $cron = $this->locking->lockCron($cronId);

                if ($cron === null || ! $cron->status->isActive() || $cron->next_due_at === null || $cron->next_due_at->isFuture()) {
                    return null;
                }

                $schedule = ChatCronScheduleFactory::fromCron($cron);
                $moment = now();
                $count = $cron->scheduled_count;
                $limit = (int) config('envai.crons.scan_slot_batch_size');
                $inserted = 0;

                while ($inserted < $limit) {
                    $slot = ChatCronScheduleCursor::nextSlot($schedule, $cron->repeat_count, $cron->max_until, $count);

                    if ($slot === null || $slot->greaterThan($moment)) {
                        break;
                    }

                    $occurrence = ChatCronOccurrence::query()->firstOrCreate(
                        ['cron_id' => $cron->getKey(), 'scheduled_at' => $slot],
                        [
                            'project_id' => $cron->project_id,
                            'api_key_id' => $cron->api_key_id,
                            'execution_api_key_id' => null,
                            'prompt' => $cron->prompt,
                            'settings' => $this->snapshotSettings($cron, $schedule),
                            'status' => ChatCronOccurrenceStatus::Pending->value,
                            'attempts' => 0,
                        ],
                    );

                    if ($occurrence->wasRecentlyCreated) {
                        $inserted++;
                    }

                    $count++;
                }

                $next = ChatCronScheduleCursor::nextSlot($schedule, $cron->repeat_count, $cron->max_until, $count);
                $attributes = [
                    'scheduled_count' => $count,
                    'next_due_at' => $next,
                    'status' => $next === null ? ChatCronStatus::Completed : ChatCronStatus::Active,
                ];

                if ($next === null) {
                    $attributes['prompt'] = '';
                }

                $cron->forceFill($attributes)->save();

                return $next === null ? $cron->origin_chat_id : null;
            });

            if ($releaseOriginGuard !== null) {
                $this->guards->releaseForChat($releaseOriginGuard);
            }
        }
    }

    private function recoverStaleDispatches(): void
    {
        $occurrenceIds = ChatCronOccurrence::query()
            ->where('status', ChatCronOccurrenceStatus::Dispatching->value)
            ->where('lease_expires_at', '<=', now())
            ->orderBy('id')
            ->limit((int) config('envai.crons.dispatch_batch_size'))
            ->pluck('id');

        foreach ($occurrenceIds as $occurrenceId) {
            $this->terminator->recoverExpiredDispatch((string) $occurrenceId);
        }
    }

    private function reconcileUnconfirmedAdmissions(): void
    {
        $cutoff = now()->subSeconds((int) config('envai.crons.admission_grace_seconds'));

        $occurrenceIds = ChatCronOccurrence::query()
            ->where('status', ChatCronOccurrenceStatus::Admitted->value)
            ->where('updated_at', '<=', $cutoff)
            ->orderBy('id')
            ->limit((int) config('envai.crons.dispatch_batch_size'))
            ->pluck('id');

        foreach ($occurrenceIds as $occurrenceId) {
            $this->terminator->failUnconfirmedAdmission((string) $occurrenceId, $cutoff);
        }
    }

    private function dispatchPendingOccurrences(): void
    {
        $occurrenceIds = ChatCronOccurrence::query()
            ->where('status', ChatCronOccurrenceStatus::Pending->value)
            ->where('attempts', '<', ChatCronOccurrence::MAX_DELIVERY_ATTEMPTS)
            ->where(function ($query): void {
                $query->whereNull('retry_at')->orWhere('retry_at', '<=', now());
            })
            ->orderBy('scheduled_at')
            ->orderBy('id')
            ->limit((int) config('envai.crons.dispatch_batch_size'))
            ->pluck('id');

        foreach ($occurrenceIds as $occurrenceId) {
            DeliverChatCronOccurrence::dispatch($occurrenceId);
        }
    }

    private function pruneTerminalMetadata(): void
    {
        $cutoff = now()->subDays((int) config('envai.crons.terminal_retention_days'));

        $occurrenceIds = $this->turnProtection->prunableTerminalOccurrenceIds(
            $cutoff,
            (int) config('envai.crons.dispatch_batch_size'),
        );

        foreach ($occurrenceIds as $occurrenceId) {
            DB::transaction(function () use ($occurrenceId, $cutoff): void {
                [$cron, $occurrence] = $this->locking->lockOccurrence((string) $occurrenceId);

                if ($cron === null || $occurrence === null
                    || ! $occurrence->status->isTerminal()
                    || $occurrence->updated_at->greaterThanOrEqualTo($cutoff)
                    || $this->turnProtection->protectsOccurrence($cron, $occurrence)) {
                    return;
                }

                $occurrence->delete();
            });
        }
    }

    private function snapshotSettings(ChatCron $cron, ChatCronSchedule $schedule): array
    {
        return [
            ...$schedule->snapshot(),
            'target_mode' => $cron->mode->value,
            'repeat_count' => $cron->repeat_count,
            'until' => $cron->until?->toIso8601String(),
        ];
    }
}
