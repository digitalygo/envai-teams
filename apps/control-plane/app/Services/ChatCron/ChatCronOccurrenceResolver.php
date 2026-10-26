<?php

declare(strict_types=1);

namespace App\Services\ChatCron;

use App\Exceptions\CronApiException;
use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\ChatCronOccurrence;
use App\Models\Team;
use App\Models\Workspace;
use App\Services\ChatCron\Enums\ChatCronMode;
use App\Services\ChatCron\Enums\ChatCronOccurrenceStatus;
use Illuminate\Support\Facades\DB;

final class ChatCronOccurrenceResolver
{
    public function __construct(
        private readonly ChatCronGuardService $guards,
        private readonly ChatCronLocking $locking,
        private readonly ChatCronOriginAccess $originAccess,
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

                        if (! in_array($occurrence->status, [ChatCronOccurrenceStatus::Admitted, ChatCronOccurrenceStatus::Delivered], true)) {
                            $this->originAccess->assertActiveCronOrigin($cron);
                        }

                        return $occurrence->destination_chat_id;
                    }

                    if (in_array($occurrence->status, [ChatCronOccurrenceStatus::Admitted, ChatCronOccurrenceStatus::Delivered], true)) {
                        throw CronApiException::conflict('occurrence_destination_conflict');
                    }

                    $this->originAccess->assertActiveCronOrigin($cron);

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

            $this->originAccess->assertActiveCronOrigin($cron);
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
            ->where('project_id', $cron->project_id)
            ->first();
        $team = Team::query()
            ->whereKey($cron->team_id)
            ->where('project_id', $cron->project_id)
            ->first();

        if ($workspace === null || $team === null) {
            throw CronApiException::conflict('occurrence_destination_conflict');
        }

        $chat = new Chat(['team_id' => $team->getKey()]);
        $chat->forceFill([
            'project_id' => $cron->project_id,
            'created_by_user_id' => null,
        ]);
        $workspace->chats()->save($chat);

        return $chat->getKey();
    }

    private function destinationMatchesScope(ChatCron $cron, string $destinationChatId): bool
    {
        return Chat::query()
            ->whereKey($destinationChatId)
            ->where('project_id', $cron->project_id)
            ->where('workspace_id', $cron->workspace_id)
            ->where('team_id', $cron->team_id)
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
