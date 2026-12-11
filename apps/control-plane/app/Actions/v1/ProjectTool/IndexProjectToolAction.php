<?php

declare(strict_types=1);

namespace App\Actions\v1\ProjectTool;

use App\Http\Requests\v1\ProjectTool\IndexProjectToolRequest;
use App\Http\Resources\v1\ProjectTool\ProjectToolCollection;
use App\Models\ProjectTool;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Database\Eloquent\Collection as EloquentCollection;
use Lorisleiva\Actions\Concerns\AsAction;

final class IndexProjectToolAction
{
    use AsAction;

    public function handle(ProjectContext $context): EloquentCollection
    {
        return ProjectTool::query()
            ->where('project_id', $context->projectId())
            ->orderBy('created_at')
            ->orderBy('id')
            ->get();
    }

    public function asController(IndexProjectToolRequest $request, ProjectContext $context): ProjectToolCollection
    {
        return new ProjectToolCollection($this->handle($context));
    }
}
