<?php

declare(strict_types=1);

namespace App\Services\ChatCron;

use App\Models\ChatCron;
use App\Models\ChatCronOccurrence;
use App\Services\ChatCron\Enums\ChatCronOccurrenceStatus;
use Carbon\CarbonInterface;
use Illuminate\Support\Facades\DB;

final class ChatCronOccurrenceTerminator
{
    public function __construct(
        private readonly ChatCronGuardService $guards,
        private readonly ChatCronLocking $locking,
    ) {}

    public function deliver(ChatCronOccurrence $occurrence, string $leaseToken, CronDeliveryResult $result): bool
    {
        [$delivered, $releasedChatIds] = DB::transaction(function () use ($occurrence, $leaseToken, $result): array {
            [$cron, $locked] = $this->locking->lockOccurrence($occurrence->getKey());

            if ($cron === null || $locked === null) {
                return [false, []];
            }

            if ($locked->status === ChatCronOccurrenceStatus::Admitted) {
                if (! $result->matchesAdmission($cron, $locked)) {
                    return [false, []];
                }

                $affected = ChatCronOccurrence::query()
                    ->whereKey($locked->getKey())
                    ->where('status', ChatCronOccurrenceStatus::Admitted->value)
                    ->where('turn_id', $result->turnId)
                    ->where('dispatch_mode', $result->dispatchMode)
                    ->update([
                        'status' => ChatCronOccurrenceStatus::Delivered->value,
                        'prompt' => null,
                        'lease_token' => null,
                        'lease_expires_at' => null,
                        'retry_at' => null,
                        'updated_at' => now(),
                    ]);

                if ($affected !== 1) {
                    return [false, []];
                }

                ChatCron::query()->whereKey($cron->getKey())->increment('delivery_count');

                return [true, $this->protectedChatIds($cron, $locked)];
            }

            if ($locked->status !== ChatCronOccurrenceStatus::Dispatching
                || $locked->lease_token === null
                || ! hash_equals($locked->lease_token, $leaseToken)) {
                return [false, []];
            }

            $this->markFailed($locked, 'delivery_admission_missing');

            return [false, $this->protectedChatIds($cron, $locked)];
        });

        $this->releaseChatIds($releasedChatIds);

        return $delivered;
    }

    public function failDispatch(ChatCronOccurrence $occurrence, string $leaseToken, string $errorCode): bool
    {
        $releasedChatIds = DB::transaction(function () use ($occurrence, $leaseToken, $errorCode): array {
            [$cron, $locked] = $this->locking->lockOccurrence($occurrence->getKey());

            if ($cron === null || $locked === null
                || $locked->status !== ChatCronOccurrenceStatus::Dispatching
                || $locked->lease_token === null
                || ! hash_equals($locked->lease_token, $leaseToken)) {
                return [];
            }

            $this->markFailed($locked, $errorCode);

            return $this->protectedChatIds($cron, $locked);
        });

        $this->releaseChatIds($releasedChatIds);

        return $releasedChatIds !== [];
    }

    public function retryDispatch(ChatCronOccurrence $occurrence, string $leaseToken, int $delaySeconds): bool
    {
        return DB::transaction(function () use ($occurrence, $leaseToken, $delaySeconds): bool {
            [, $locked] = $this->locking->lockOccurrence($occurrence->getKey());

            if ($locked === null
                || $locked->status !== ChatCronOccurrenceStatus::Dispatching
                || $locked->lease_token === null
                || ! hash_equals($locked->lease_token, $leaseToken)) {
                return false;
            }

            if ($locked->attempts >= ChatCronOccurrence::MAX_DELIVERY_ATTEMPTS) {
                return false;
            }

            $locked->forceFill([
                'status' => ChatCronOccurrenceStatus::Pending,
                'lease_token' => null,
                'lease_expires_at' => null,
                'retry_at' => now()->addSeconds($delaySeconds),
            ])->save();

            return true;
        });
    }

    public function recoverExpiredDispatch(string $occurrenceId): ?string
    {
        [$status, $releasedChatIds] = DB::transaction(function () use ($occurrenceId): array {
            [$cron, $locked] = $this->locking->lockOccurrence($occurrenceId);

            if ($cron === null || $locked === null
                || $locked->status !== ChatCronOccurrenceStatus::Dispatching
                || $locked->lease_expires_at === null
                || $locked->lease_expires_at->isFuture()) {
                return [null, []];
            }

            if ($locked->attempts >= ChatCronOccurrence::MAX_DELIVERY_ATTEMPTS) {
                $this->markFailed($locked, 'delivery_attempts_exhausted');

                return [ChatCronOccurrenceStatus::Failed->value, $this->protectedChatIds($cron, $locked)];
            }

            $locked->forceFill([
                'status' => ChatCronOccurrenceStatus::Pending,
                'lease_token' => null,
                'lease_expires_at' => null,
                'retry_at' => null,
            ])->save();

            return [ChatCronOccurrenceStatus::Pending->value, []];
        });

        $this->releaseChatIds($releasedChatIds);

        return $status;
    }

    public function failExhaustedOccurrence(string $occurrenceId): bool
    {
        $releasedChatIds = DB::transaction(function () use ($occurrenceId): array {
            [$cron, $locked] = $this->locking->lockOccurrence($occurrenceId);

            if ($cron === null || $locked === null
                || ! in_array($locked->status, [ChatCronOccurrenceStatus::Pending, ChatCronOccurrenceStatus::Dispatching], true)
                || $locked->attempts < ChatCronOccurrence::MAX_DELIVERY_ATTEMPTS) {
                return [];
            }

            $this->markFailed($locked, 'delivery_attempts_exhausted');

            return $this->protectedChatIds($cron, $locked);
        });

        $this->releaseChatIds($releasedChatIds);

        return $releasedChatIds !== [];
    }

    public function failUnconfirmedAdmission(string $occurrenceId, CarbonInterface $cutoff): bool
    {
        $releasedChatIds = DB::transaction(function () use ($occurrenceId, $cutoff): array {
            [$cron, $locked] = $this->locking->lockOccurrence($occurrenceId);

            if ($cron === null || $locked === null
                || $locked->status !== ChatCronOccurrenceStatus::Admitted
                || $locked->updated_at->greaterThan($cutoff)) {
                return [];
            }

            $this->markFailed($locked, 'admission_unconfirmed');

            return $this->protectedChatIds($cron, $locked);
        });

        $this->releaseChatIds($releasedChatIds);

        return $releasedChatIds !== [];
    }

    private function markFailed(ChatCronOccurrence $occurrence, string $errorCode): void
    {
        $occurrence->forceFill([
            'status' => ChatCronOccurrenceStatus::Failed,
            'prompt' => null,
            'last_error_code' => $errorCode,
            'lease_token' => null,
            'lease_expires_at' => null,
            'retry_at' => null,
        ])->save();
    }

    private function protectedChatIds(ChatCron $cron, ChatCronOccurrence $occurrence): array
    {
        return array_values(array_unique(array_filter([
            $occurrence->destination_chat_id,
            $cron->origin_chat_id,
        ], 'is_string')));
    }

    private function releaseChatIds(array $chatIds): void
    {
        foreach ($chatIds as $chatId) {
            $this->guards->releaseForChat($chatId);
        }
    }
}
