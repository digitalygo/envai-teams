<?php

declare(strict_types=1);

namespace App\Services\ChatCron;

use App\Exceptions\CronApiException;
use App\Models\ChatCron;
use App\Models\ChatCronOccurrence;
use App\Services\ChatCron\Enums\ChatCronMode;

final class ChatCronOccurrenceSettings
{
    public static function targetMode(ChatCronOccurrence $occurrence): ChatCronMode
    {
        $settings = $occurrence->settings;
        $value = is_array($settings) ? ($settings['target_mode'] ?? null) : null;
        $mode = is_string($value) ? ChatCronMode::tryFrom($value) : null;

        if ($mode === null) {
            throw CronApiException::conflict('occurrence_settings_invalid');
        }

        return $mode;
    }

    public static function targetChatId(ChatCron $cron, ChatCronOccurrence $occurrence): ?string
    {
        return match (self::targetMode($occurrence)) {
            ChatCronMode::SameChat => $cron->origin_chat_id,
            ChatCronMode::NewChat => $occurrence->destination_chat_id,
        };
    }
}
