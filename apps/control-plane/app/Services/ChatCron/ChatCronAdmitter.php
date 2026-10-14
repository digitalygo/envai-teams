<?php

declare(strict_types=1);

namespace App\Services\ChatCron;

use App\Exceptions\CronApiException;
use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\ChatCronOccurrence;
use App\Services\ChatCron\Enums\ChatCronDispatchMode;
use App\Services\ChatCron\Enums\ChatCronMode;
use App\Services\ChatCron\Enums\ChatCronOccurrenceStatus;
use Illuminate\Support\Facades\DB;

final class ChatCronAdmitter
{
    public function __construct(
        private readonly ChatCronLocking $locking,
    ) {}

    public function admit(
        ChatCronOccurrence $occurrence,
        string $leaseToken,
        string $turnId,
        ChatCronDispatchMode $dispatchMode,
    ): ChatCronAdmission {
        return DB::transaction(function () use ($occurrence, $leaseToken, $turnId, $dispatchMode): ChatCronAdmission {
            [$cron, $locked] = $this->locking->lockOccurrence($occurrence->getKey());

            if ($cron === null || $locked === null) {
                throw CronApiException::notFound('occurrence_not_found');
            }

            if (in_array($locked->status, [ChatCronOccurrenceStatus::Admitted, ChatCronOccurrenceStatus::Delivered], true)) {
                return new ChatCronAdmission($locked->load('cron'), false);
            }

            if ($locked->status !== ChatCronOccurrenceStatus::Dispatching) {
                throw CronApiException::conflict('occurrence_terminal');
            }

            $this->assertLease($locked, $leaseToken);
            $this->assertTargetScope($cron, $locked);

            if ($turnId === '') {
                throw CronApiException::conflict('occurrence_receipt_invalid');
            }

            $affected = ChatCronOccurrence::query()
                ->whereKey($locked->getKey())
                ->where('status', ChatCronOccurrenceStatus::Dispatching->value)
                ->where('lease_token', $leaseToken)
                ->where('lease_expires_at', '>', now())
                ->update([
                    'status' => ChatCronOccurrenceStatus::Admitted->value,
                    'turn_id' => $turnId,
                    'dispatch_mode' => $dispatchMode->value,
                    'lease_token' => null,
                    'lease_expires_at' => null,
                    'retry_at' => null,
                    'updated_at' => now(),
                ]);

            if ($affected === 1) {
                return new ChatCronAdmission($locked->fresh()->load('cron'), true);
            }

            $current = $locked->fresh();

            if (in_array($current->status, [ChatCronOccurrenceStatus::Admitted, ChatCronOccurrenceStatus::Delivered], true)) {
                return new ChatCronAdmission($current->load('cron'), false);
            }

            throw CronApiException::conflict('occurrence_not_dispatching');
        });
    }

    private function assertTargetScope(ChatCron $cron, ChatCronOccurrence $occurrence): void
    {
        $mode = ChatCronOccurrenceSettings::targetMode($occurrence);

        if ($mode === ChatCronMode::SameChat) {
            if ($occurrence->destination_chat_id !== null) {
                throw CronApiException::conflict('occurrence_settings_invalid');
            }

            return;
        }

        if ($occurrence->destination_chat_id === null
            || ! Chat::query()
                ->whereKey($occurrence->destination_chat_id)
                ->where('workspace_id', $cron->workspace_id)
                ->where('user_id', $cron->user_id)
                ->exists()) {
            throw CronApiException::conflict('occurrence_destination_conflict');
        }
    }

    private function assertLease(ChatCronOccurrence $occurrence, string $leaseToken): void
    {
        if ($leaseToken === ''
            || $occurrence->lease_token === null
            || ! hash_equals($occurrence->lease_token, $leaseToken)
            || $occurrence->lease_expires_at === null
            || $occurrence->lease_expires_at->isPast()
        ) {
            throw CronApiException::conflict('occurrence_lease_invalid');
        }
    }
}
