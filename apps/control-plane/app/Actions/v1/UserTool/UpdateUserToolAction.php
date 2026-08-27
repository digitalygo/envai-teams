<?php

declare(strict_types=1);

namespace App\Actions\v1\UserTool;

use App\Http\Requests\v1\UserTool\UpdateUserToolRequest;
use App\Http\Resources\v1\UserTool\UserToolResource;
use App\Models\UserTool;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class UpdateUserToolAction
{
    use AsAction;

    public function handle(Collection $data, UserTool $tool): UserTool
    {
        $tool->update($data->only([
            'description',
            'parameters',
            'timeout_seconds',
        ])->all());

        return $tool;
    }

    public function asController(UpdateUserToolRequest $request, UserTool $tool): UserToolResource
    {
        return new UserToolResource($this->handle(collect($request->validated()), $tool));
    }
}
