<?php

declare(strict_types=1);

namespace App\Actions\v1\UserTool;

use App\Http\Requests\v1\UserTool\StoreUserToolRequest;
use App\Http\Resources\v1\UserTool\UserToolResource;
use App\Models\User;
use App\Models\UserTool;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class StoreUserToolAction
{
    use AsAction;

    public function handle(Collection $data, User $user): UserTool
    {
        $tool = new UserTool($data->only([
            'name',
            'kind',
            'description',
            'parameters',
            'timeout_seconds',
        ])->all());
        $tool->owner()->associate($user);
        $tool->save();

        return $tool;
    }

    public function asController(StoreUserToolRequest $request): JsonResponse
    {
        $tool = $this->handle(collect($request->validated()), $request->user());

        return (new UserToolResource($tool))
            ->response()
            ->setStatusCode(201);
    }
}
