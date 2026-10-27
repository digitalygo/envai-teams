<?php

declare(strict_types=1);

namespace App\Actions\v1\ProjectSkill;

use App\Http\Requests\v1\ProjectSkill\IndexProjectSkillRequest;
use App\Http\Resources\v1\ProjectSkill\ProjectSkillCollection;
use App\Models\ProjectSkill;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Database\Eloquent\Collection as EloquentCollection;
use Lorisleiva\Actions\Concerns\AsAction;

final class IndexProjectSkillAction
{
    use AsAction;

    public function handle(ProjectContext $context): EloquentCollection
    {
        return ProjectSkill::query()
            ->where('project_id', $context->projectId())
            ->orderBy('name')
            ->orderBy('id')
            ->get();
    }

    public function asController(IndexProjectSkillRequest $request, ProjectContext $context): ProjectSkillCollection
    {
        return new ProjectSkillCollection($this->handle($context));
    }
}
