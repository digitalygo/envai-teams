<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Agent;

use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class AgentResource extends JsonResource
{
    /**
     * @return array<string, mixed>
     */
    public function toArray(Request $request): array
    {
        return [
            'id' => $this->id,
            'project_id' => $this->project_id,
            'created_by_user_id' => $this->created_by_user_id,
            'name' => $this->name,
            'description' => $this->description,
            'system_prompt' => $this->system_prompt,
            'model' => $this->model,
            'mode' => $this->mode,
            'tools_enabled' => $this->tools_enabled,
            'external_tools_enabled' => $this->external_tools_enabled,
            'permissions' => $this->permissions,
            'can_write_knowledge' => $this->can_write_knowledge,
            'can_write_skills' => $this->can_write_skills,
            'config' => $this->config,
            'created_at' => $this->created_at,
            'updated_at' => $this->updated_at,
        ];
    }
}
