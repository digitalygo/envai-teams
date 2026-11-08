<?php

declare(strict_types=1);

namespace App\Services\ChatCron;

use App\Exceptions\CronApiException;
use App\Models\ChatCron;
use App\Models\ChatCronOccurrence;
use App\Services\ChatCron\Enums\ChatCronOccurrenceStatus;
use App\Services\ChatCron\Enums\ChatCronStatus;
use Illuminate\Support\Facades\DB;

final class ChatCronCanceller
{
    public function __construct(
        private readonly ChatCronGuardService $guards,
        private readonly ChatCronLocking $locking,
    ) {}

    public function cancel(ChatCron $cron): ChatCron
    {
        $releasedChatIds = DB::transaction(function () use ($cron): array {
            $locked = $this->locking->lockCron(
                $cron->getKey(),
                [],
                fn (): array => ChatCronOccurrence::query()
                    ->where('cron_id', $cron->getKey())
                    ->whereNotNull('destination_chat_id')
                    ->orderBy('destination_chat_id')
                    ->pluck('destination_chat_id')
                    ->all(),
            );

            if ($locked === null) {
                throw CronApiException::notFound();
            }

            if ($locked->status === ChatCronStatus::Cancelled) {
                return [];
            }

            $occurrences = ChatCronOccurrence::query()
                ->where('cron_id', $locked->getKey())
                ->orderBy('id')
                ->lockForUpdate()
                ->get();

            $chatIds = $occurrences
                ->pluck('destination_chat_id')
                ->filter()
                ->push($locked->origin_chat_id)
                ->unique()
                ->values()
                ->all();

            foreach ($occurrences as $occurrence) {
                if (! in_array($occurrence->status, [ChatCronOccurrenceStatus::Pending, ChatCronOccurrenceStatus::Dispatching], true)) {
                    continue;
                }

                $occurrence->forceFill([
                    'status' => ChatCronOccurrenceStatus::Cancelled,
                    'prompt' => null,
                    'lease_token' => null,
                    'lease_expires_at' => null,
                    'retry_at' => null,
                ])->save();
            }

            $locked->forceFill([
                'status' => ChatCronStatus::Cancelled,
                'next_due_at' => null,
                'prompt' => '',
            ])->save();

            return $chatIds;
        });

        foreach ($releasedChatIds as $chatId) {
            $this->guards->releaseForChat($chatId);
        }

        return $cron->refresh();
    }
}
