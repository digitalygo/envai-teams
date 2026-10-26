<?php

declare(strict_types=1);

namespace App\Services\ChatCron;

use App\Exceptions\CronApiException;
use App\Models\ChatCron;
use App\Models\ChatCronOccurrence;
use App\Services\ChatCron\Enums\ChatCronOccurrenceStatus;

final readonly class CronDeliveryResult
{
    private function __construct(
        public bool $accepted,
        public bool $transient,
        public int $statusCode,
        public ?string $status,
        public ?string $occurrenceId,
        public ?string $chatId,
        public ?string $turnId,
        public ?string $dispatchMode,
    ) {}

    public static function accepted(array $payload, int $statusCode): self
    {
        return new self(
            accepted: true,
            transient: false,
            statusCode: $statusCode,
            status: is_string($payload['status'] ?? null) ? $payload['status'] : null,
            occurrenceId: is_string($payload['occurrence_id'] ?? null) ? $payload['occurrence_id'] : null,
            chatId: is_string($payload['chat_id'] ?? null) ? $payload['chat_id'] : null,
            turnId: is_string($payload['turn_id'] ?? null) ? $payload['turn_id'] : null,
            dispatchMode: is_string($payload['dispatch_mode'] ?? null) ? $payload['dispatch_mode'] : null,
        );
    }

    public static function transient(int $statusCode): self
    {
        return new self(false, true, $statusCode, null, null, null, null, null);
    }

    public static function rejected(int $statusCode): self
    {
        return new self(false, false, $statusCode, null, null, null, null, null);
    }

    public function matchesAdmission(ChatCron $cron, ChatCronOccurrence $occurrence): bool
    {
        if (! $this->accepted
            || $this->status !== 'accepted'
            || $this->occurrenceId !== $occurrence->getKey()
            || $occurrence->status !== ChatCronOccurrenceStatus::Admitted
            || $occurrence->turn_id === null
            || $occurrence->dispatch_mode === null
            || $occurrence->execution_api_key_id === null
            || $this->turnId !== $occurrence->turn_id
            || $this->dispatchMode !== $occurrence->dispatch_mode->value) {
            return false;
        }

        try {
            return $this->chatId === ChatCronOccurrenceSettings::targetChatId($cron, $occurrence);
        } catch (CronApiException) {
            return false;
        }
    }
}
