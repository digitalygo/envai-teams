<?php

declare(strict_types=1);

namespace App\Actions\v1\ProjectTool;

use App\Http\Requests\v1\ProjectTool\StoreProjectToolRequest;
use App\Http\Resources\v1\ProjectTool\ProjectToolResource;
use App\Models\ProjectTool;
use App\Services\ProjectToolPIIPolicy;
use Illuminate\Validation\ValidationException;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class StoreProjectToolAction
{
    use AsAction;

    public function handle(Collection $data, ProjectContext $context): ProjectTool
    {
        if (! ProjectToolPIIPolicy::matchesInputSchema($data->get('pii', []), $data->get('parameters', []))) {
            throw ValidationException::withMessages(['pii' => 'The input policy does not match the parameters schema.']);
        }

        $tool = new ProjectTool($data->only([
            'name',
            'kind',
            'description',
            'parameters',
            'pii',
            'timeout_seconds',
        ])->all());
        $tool->forceFill([
            'project_id' => $context->projectId(),
            'created_by_user_id' => $context->actorUserId(),
        ])->save();

        return $tool;
    }

    public function asController(StoreProjectToolRequest $request, ProjectContext $context): JsonResponse
    {
        $tool = $this->handle(collect($request->validated()), $context);

        return (new ProjectToolResource($tool))
            ->response()
            ->setStatusCode(201);
    }
}
