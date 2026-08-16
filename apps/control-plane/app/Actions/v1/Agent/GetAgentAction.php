<?php

declare(strict_types=1);

namespace App\Actions\v1\Agent;

use App\Http\Requests\v1\Agent\GetAgentRequest;
use App\Http\Resources\v1\Agent\AgentResource;
use App\Models\AgentDefinition;
use Lorisleiva\Actions\Concerns\AsAction;

final class GetAgentAction
{
    use AsAction;

    public function handle(AgentDefinition $agent): AgentDefinition
    {
        return $agent;
    }

    public function asController(GetAgentRequest $request, AgentDefinition $agent): AgentResource
    {
        return new AgentResource($this->handle($agent));
    }
}
