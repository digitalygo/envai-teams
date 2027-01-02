<?php

declare(strict_types=1);

namespace App\Actions\v1\Agent;

use App\Http\Requests\v1\Agent\StoreAgentRequest;
use App\Http\Resources\v1\Agent\AgentResource;
use App\Models\AgentDefinition;
use App\Rules\ClientTurnContextProfile;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class StoreAgentAction
{
    use AsAction;

    public function handle(Collection $data, ProjectContext $context): AgentDefinition
    {
        $agent = new AgentDefinition(ClientTurnContextProfile::validate($data->only([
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
        ])->all()));
        $agent->forceFill([
            'project_id' => $context->projectId(),
            'created_by_user_id' => $context->actorUserId(),
        ])->save();

        return $agent;
    }

    public function asController(StoreAgentRequest $request, ProjectContext $context): JsonResponse
    {
        $agent = $this->handle(collect($request->validated()), $context);

        return (new AgentResource($agent))
            ->response()
            ->setStatusCode(201);
    }
}
