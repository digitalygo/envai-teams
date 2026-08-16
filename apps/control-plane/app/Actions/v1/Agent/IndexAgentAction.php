<?php

declare(strict_types=1);

namespace App\Actions\v1\Agent;

use App\Http\Requests\v1\Agent\IndexAgentRequest;
use App\Http\Resources\v1\Agent\AgentCollection;
use App\Models\AgentDefinition;
use App\Models\User;
use Illuminate\Database\Eloquent\Collection as EloquentCollection;
use Lorisleiva\Actions\Concerns\AsAction;

final class IndexAgentAction
{
    use AsAction;

    public function handle(User $user): EloquentCollection
    {
        return AgentDefinition::query()
            ->where('user_id', $user->getKey())
            ->orderBy('created_at')
            ->orderBy('id')
            ->get();
    }

    public function asController(IndexAgentRequest $request): AgentCollection
    {
        return new AgentCollection($this->handle($request->user()));
    }
}
