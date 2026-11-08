<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\ChatCron;

use App\Services\ChatCron\ChatCronOccurrenceSettings;
use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class ChatCronOccurrenceResource extends JsonResource
{
    public function toArray(Request $request): array
    {
        $cron = $this->cron;

        return [
            'occurrence_id' => $this->getKey(),
            'cron_id' => $this->cron_id,
            'project_id' => $this->project_id,
            'api_key_id' => $this->api_key_id,
            'execution_api_key_id' => $this->execution_api_key_id,
            'workspace_id' => $cron?->workspace_id,
            'origin_chat_id' => $cron?->origin_chat_id,
            'chat_id' => $this->destination_chat_id ?? $cron?->origin_chat_id,
            'team_id' => $cron?->team_id,
            'prompt' => $this->prompt,
            'scheduled_at' => $this->scheduled_at?->toIso8601String(),
            'target_mode' => ChatCronOccurrenceSettings::targetMode($this->resource)->value,
            'status' => $this->status->value,
            'turn_id' => $this->turn_id,
            'dispatch_mode' => $this->dispatch_mode?->value,
        ];
    }
}
