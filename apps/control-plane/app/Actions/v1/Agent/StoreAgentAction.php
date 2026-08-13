<?php

declare(strict_types=1);

namespace App\Actions\v1\Agent;

use App\Http\Requests\v1\Agent\StoreAgentRequest;
use App\Http\Resources\v1\Agent\AgentResource;
use App\Models\AgentDefinition;
use App\Models\User;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class StoreAgentAction
{
    use AsAction;

    public function handle(Collection $data, User $user): AgentDefinition
    {
        $agent = new AgentDefinition($data->only([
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
        $agent->owner()->associate($user);
        $agent->save();

        return $agent;
    }

    public function asController(StoreAgentRequest $request): JsonResponse
    {
        $agent = $this->handle(collect($request->validated()), $request->user());

        return (new AgentResource($agent))
            ->response()
            ->setStatusCode(201);
    }
}
