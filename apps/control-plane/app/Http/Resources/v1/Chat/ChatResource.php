<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Chat;

use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class ChatResource extends JsonResource
{
    /**
     * @return array<string, mixed>
     */
    public function toArray(Request $request): array
    {
        return [
            'id' => $this->id,
            'workspace_id' => $this->workspace_id,
            'project_id' => $this->project_id,
            'created_by_user_id' => $this->created_by_user_id,
            'team_id' => $this->team_id,
            'title' => $this->title,
            'compaction_threshold' => $this->compaction_threshold,
            'created_at' => $this->created_at,
            'updated_at' => $this->updated_at,
        ];
    }
}
