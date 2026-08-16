<?php

declare(strict_types=1);

namespace App\Actions\v1\Agent;

use App\Http\Requests\v1\Agent\UpdateAgentRequest;
use App\Http\Resources\v1\Agent\AgentResource;
use App\Models\AgentDefinition;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class UpdateAgentAction
{
    use AsAction;

    public function handle(Collection $data, AgentDefinition $agent): AgentDefinition
    {
        $agent->update($data->only([
            'name',
            'description',
            'system_prompt',
            'model',
            'mode',
            'tools_enabled',
            'external_tools_enabled',
            'permissions',
            'can_write_knowledge',
            'can_write_skills',
            'config',
        ])->all());

        return $agent;
    }

    public function asController(UpdateAgentRequest $request, AgentDefinition $agent): AgentResource
    {
        return new AgentResource($this->handle(collect($request->validated()), $agent));
    }
}
