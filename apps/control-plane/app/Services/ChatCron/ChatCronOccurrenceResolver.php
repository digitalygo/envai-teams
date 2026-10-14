<?php

declare(strict_types=1);

namespace App\Services\ChatCron;

use App\Actions\v1\Chat\StoreChatAction;
use App\Exceptions\CronApiException;
use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\ChatCronOccurrence;
use App\Models\User;
use App\Models\Workspace;
use App\Services\ChatCron\Enums\ChatCronMode;
use App\Services\ChatCron\Enums\ChatCronOccurrenceStatus;
use Illuminate\Support\Facades\DB;

final class ChatCronOccurrenceResolver
{
    public function __construct(
        private readonly ChatCronGuardService $guards,
        private readonly ChatCronLocking $locking,
    ) {}

    public function resolve(ChatCronOccurrence $occurrence, string $leaseToken): ChatCronOccurrence
    {
        return DB::transaction(function () use ($occurrence, $leaseToken): ChatCronOccurrence {
            [$cron, $locked, $preparedDestination] = $this->locking->lockOccurrenceForResolution(
                $occurrence->getKey(),
                function (ChatCron $cron, ChatCronOccurrence $occurrence): ?string {
                    $mode = ChatCronOccurrenceSettings::targetMode($occurrence);

                    if ($mode === ChatCronMode::SameChat) {
                        if ($occurrence->destination_chat_id !== null) {
                            throw CronApiException::conflict('occurrence_settings_invalid');
                        }

                        return null;
                    }

                    if ($occurrence->destination_chat_id !== null) {
                        if (! $this->destinationMatchesScope($cron, $occurrence->destination_chat_id)) {
                            throw CronApiException::conflict('occurrence_destination_conflict');
                        }

                        return $occurrence->destination_chat_id;
                    }

                    if (in_array($occurrence->status, [ChatCronOccurrenceStatus::Admitted, ChatCronOccurrenceStatus::Delivered], true)) {
                        throw CronApiException::conflict('occurrence_destination_conflict');
                    }

                    return $this->createDestinationChat($cron);
                },
            );

            if ($cron === null || $locked === null) {
                throw CronApiException::notFound('occurrence_not_found');
            }

            if (in_array($locked->status, [ChatCronOccurrenceStatus::Admitted, ChatCronOccurrenceStatus::Delivered], true)) {
                return $locked->load('cron');
            }

            if ($locked->status !== ChatCronOccurrenceStatus::Dispatching) {
                throw CronApiException::conflict('occurrence_not_dispatching');
            }

            $this->assertLease($locked, $leaseToken);

            if (ChatCronOccurrenceSettings::targetMode($locked) === ChatCronMode::NewChat) {
                if (! is_string($preparedDestination)
                    || ! $this->destinationMatchesScope($cron, $preparedDestination)
                    || ($locked->destination_chat_id !== null && $locked->destination_chat_id !== $preparedDestination)) {
                    throw CronApiException::conflict('occurrence_destination_conflict');
                }

                if ($locked->destination_chat_id === null) {
                    $locked->forceFill(['destination_chat_id' => $preparedDestination])->save();
                }

                $this->guards->protectLocked($cron, $preparedDestination);
            }

            return $locked->load('cron');
        });
    }

    private function createDestinationChat(ChatCron $cron): string
    {
        $workspace = Workspace::query()
            ->whereKey($cron->workspace_id)
            ->where('user_id', $cron->user_id)
            ->first();

        $user = User::query()->whereKey($cron->user_id)->first();

        if ($workspace === null || $user === null) {
            throw CronApiException::conflict('occurrence_destination_conflict');
        }

        $chat = StoreChatAction::make()->handle(collect(['team_id' => $cron->team_id]), $workspace, $user);

        return $chat->getKey();
    }

    private function destinationMatchesScope(ChatCron $cron, string $destinationChatId): bool
    {
        return Chat::query()
            ->whereKey($destinationChatId)
            ->where('workspace_id', $cron->workspace_id)
            ->where('user_id', $cron->user_id)
            ->exists();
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
