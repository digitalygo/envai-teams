<?php

declare(strict_types=1);

namespace App\Actions\v1\ProjectTool;

use App\Http\Requests\v1\ProjectTool\GetProjectToolRequest;
use App\Http\Resources\v1\ProjectTool\ProjectToolResource;
use App\Models\ProjectTool;
use Lorisleiva\Actions\Concerns\AsAction;

final class GetProjectToolAction
{
    use AsAction;

    public function handle(ProjectTool $tool): ProjectTool
    {
        return $tool;
    }

    public function asController(GetProjectToolRequest $request, ProjectTool $tool): ProjectToolResource
    {
        return new ProjectToolResource($this->handle($tool));
    }
}
