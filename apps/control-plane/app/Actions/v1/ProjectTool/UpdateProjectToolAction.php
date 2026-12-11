<?php

declare(strict_types=1);

namespace App\Actions\v1\ProjectTool;

use App\Http\Requests\v1\ProjectTool\UpdateProjectToolRequest;
use App\Http\Resources\v1\ProjectTool\ProjectToolResource;
use App\Models\ProjectTool;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class UpdateProjectToolAction
{
    use AsAction;

    public function handle(Collection $data, ProjectTool $tool): ProjectTool
    {
        $tool->update($data->only([
            'description',
            'parameters',
            'timeout_seconds',
        ])->all());

        return $tool;
    }

    public function asController(UpdateProjectToolRequest $request, ProjectTool $tool): ProjectToolResource
    {
        return new ProjectToolResource($this->handle(collect($request->validated()), $tool));
    }
}
