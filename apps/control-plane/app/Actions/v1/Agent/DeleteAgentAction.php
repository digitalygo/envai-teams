<?php

declare(strict_types=1);

namespace App\Actions\v1\Agent;

use App\Http\Requests\v1\Agent\DeleteAgentRequest;
use App\Models\AgentDefinition;
use Illuminate\Http\Response;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\ConflictHttpException;

final class DeleteAgentAction
{
    use AsAction;

    public function handle(AgentDefinition $agent): void
    {
        DB::transaction(function () use ($agent): void {
            $live = AgentDefinition::query()
                ->whereKey($agent->getKey())
                ->whereNull('deleted_at')
                ->lockForUpdate()
                ->firstOrFail();

            if ($live->orchestratedTeams()->exists()) {
                throw new ConflictHttpException('Cannot delete an agent that is the orchestrator of at least one team.');
            }

            DB::table('team_agents')->where('agent_definition_id', $live->getKey())->delete();

            $live->forceFill([
                'name' => 'deleted-'.$live->getKey(),
                'description' => null,
                'system_prompt' => '',
                'model' => null,
                'mode' => 'subagent',
                'tools_enabled' => [],
                'external_tools_enabled' => [],
                'permissions' => [],
                'config' => [],
                'can_write_knowledge' => false,
                'can_write_skills' => false,
            ])->save();

            $live->delete();
        });
    }

    public function asController(DeleteAgentRequest $request, AgentDefinition $agent): Response
    {
        $this->handle($agent);

        return response()->noContent();
    }
}
