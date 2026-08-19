<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Completion;

use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class CompletionResource extends JsonResource
{
    /**
     * @return array<string, mixed>
     */
    public function toArray(Request $request): array
    {
        return [
            'id' => $this->id,
            'workspace_id' => $this->workspace_id,
            'chat_id' => $this->chat_id,
            'team_id' => $this->team_id,
            'user_id' => $this->user_id,
            'model_orchestrator' => $this->model_orchestrator,
            'models_subagents' => $this->models_subagents,
            'started_at' => $this->started_at,
            'finished_at' => $this->finished_at,
            'duration_ms' => $this->duration_ms,
            'usage' => $this->usage,
            'cost_usd' => (float) $this->cost_usd,
            'status' => $this->status,
            'finish_reason' => $this->finish_reason,
            'content_hash' => $this->content_hash,
            'created_at' => $this->created_at,
            'updated_at' => $this->updated_at,
        ];
    }
}
