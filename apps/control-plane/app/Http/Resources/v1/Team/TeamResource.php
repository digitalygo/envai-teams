<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Team;

use App\Models\AgentDefinition;
use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class TeamResource extends JsonResource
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
            'orchestrator_id' => $this->orchestrator_id,
            'members' => $this->members
                ->sortBy('pivot.position')
                ->values()
                ->map(fn (AgentDefinition $agent): array => [
                    'agent_definition_id' => $agent->getKey(),
                    'name' => $agent->name,
                    'position' => $agent->pivot->position,
                    'role' => $agent->pivot->role,
                ]),
            'created_at' => $this->created_at,
            'updated_at' => $this->updated_at,
        ];
    }
}
