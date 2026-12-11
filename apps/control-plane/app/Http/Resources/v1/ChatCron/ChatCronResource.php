<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\ChatCron;

use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class ChatCronResource extends JsonResource
{
    public function toArray(Request $request): array
    {
        return [
            'id' => $this->getKey(),
            'workspace_id' => $this->workspace_id,
            'origin_chat_id' => $this->origin_chat_id,
            'team_id' => $this->team_id,
            'target_mode' => $this->mode->value,
            'prompt' => $this->prompt,
            'interval_minutes' => $this->interval_minutes,
            'daily_at' => $this->daily_at,
            'timezone' => $this->timezone,
            'start_at' => $this->start_at?->toIso8601String(),
            'repeat_count' => $this->repeat_count,
            'until' => $this->until?->toIso8601String(),
            'status' => $this->status->value,
            'scheduled_count' => $this->scheduled_count,
            'delivery_count' => $this->delivery_count,
            'next_due_at' => $this->next_due_at?->toIso8601String(),
            'max_until' => $this->max_until?->toIso8601String(),
            'created_at' => $this->created_at?->toIso8601String(),
            'updated_at' => $this->updated_at?->toIso8601String(),
        ];
    }
}
