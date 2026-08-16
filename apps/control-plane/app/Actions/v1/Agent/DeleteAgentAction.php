<?php

declare(strict_types=1);

namespace App\Actions\v1\Agent;

use App\Http\Requests\v1\Agent\DeleteAgentRequest;
use App\Models\AgentDefinition;
use Illuminate\Http\Response;
use Illuminate\Validation\ValidationException;
use Lorisleiva\Actions\Concerns\AsAction;

final class DeleteAgentAction
{
    use AsAction;

    public function handle(AgentDefinition $agent): void
    {
        if ($agent->orchestratedTeams()->exists()) {
            throw ValidationException::withMessages([
                'agent' => ['Cannot delete an agent that is the orchestrator of at least one team.'],
            ]);
        }

        $agent->delete();
    }

    public function asController(DeleteAgentRequest $request, AgentDefinition $agent): Response
    {
        $this->handle($agent);

        return response()->noContent();
    }
}
