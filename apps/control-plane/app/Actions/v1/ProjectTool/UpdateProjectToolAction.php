<?php

declare(strict_types=1);

namespace App\Actions\v1\ProjectTool;

use App\Http\Requests\v1\ProjectTool\UpdateProjectToolRequest;
use App\Http\Resources\v1\ProjectTool\ProjectToolResource;
use App\Models\ProjectTool;
use App\Services\ProjectToolPIIPolicy;
use Illuminate\Support\Collection;
use Illuminate\Validation\ValidationException;
use Lorisleiva\Actions\Concerns\AsAction;

final class UpdateProjectToolAction
{
    use AsAction;

    public function handle(Collection $data, ProjectTool $tool): ProjectTool
    {
        if (! ProjectToolPIIPolicy::matchesInputSchema($data->get('pii', $tool->pii ?? []), $data->get('parameters', $tool->parameters))) {
            throw ValidationException::withMessages(['pii' => 'The input policy does not match the parameters schema.']);
        }

        $tool->update($data->only([
            'description',
            'parameters',
            'pii',
            'timeout_seconds',
        ])->all());

        return $tool;
    }

    public function asController(UpdateProjectToolRequest $request, ProjectTool $tool): ProjectToolResource
    {
        return new ProjectToolResource($this->handle(collect($request->validated()), $tool));
    }
}
