<?php

declare(strict_types=1);

namespace App\Actions\v1\Agent;

use App\Http\Requests\v1\Agent\UpdateAgentRequest;
use App\Http\Resources\v1\Agent\AgentResource;
use App\Models\AgentDefinition;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\ConflictHttpException;

final class UpdateAgentAction
{
    use AsAction;

    public function handle(Collection $data, AgentDefinition $agent): AgentDefinition
    {
        return DB::transaction(function () use ($data, $agent): AgentDefinition {
            $live = AgentDefinition::query()
                ->whereKey($agent->getKey())
                ->whereNull('deleted_at')
                ->lockForUpdate()
                ->firstOrFail();

            if ($live->mode === 'primary'
                && $data->get('mode') === 'subagent'
                && $live->orchestratedTeams()->exists()) {
                throw new ConflictHttpException('Cannot change the mode of an agent that is the orchestrator of at least one team.');
            }

            $live->update($data->only([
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

            return $live;
        });
    }

    public function asController(UpdateAgentRequest $request, AgentDefinition $agent): AgentResource
    {
        return new AgentResource($this->handle(collect($request->validated()), $agent));
    }
}
