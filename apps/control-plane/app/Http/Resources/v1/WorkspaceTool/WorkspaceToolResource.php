<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\WorkspaceTool;

use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class WorkspaceToolResource extends JsonResource
{
    /**
     * @return array<string, mixed>
     */
    public function toArray(Request $request): array
    {
        return [
            'id' => $this->id,
            'workspace_id' => $this->workspace_id,
            'user_id' => $this->user_id,
            'name' => $this->name,
            'kind' => $this->kind,
            'description' => $this->description,
            'parameters' => $this->parameters,
            'timeout_seconds' => $this->timeout_seconds,
            'created_at' => $this->created_at,
            'updated_at' => $this->updated_at,
        ];
    }
}
