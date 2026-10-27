<?php

declare(strict_types=1);

namespace App\Actions\v1\ProjectSkill;

use App\Http\Requests\v1\ProjectSkill\GetProjectSkillRequest;
use App\Http\Resources\v1\ProjectSkill\ProjectSkillResource;
use App\Models\Project;
use App\Models\ProjectSkill;
use App\Services\Tenancy\ProjectContext;
use Lorisleiva\Actions\Concerns\AsAction;

final class GetProjectSkillAction
{
    use AsAction;

    public function handle(string $skillId, ProjectContext $context): ProjectSkill
    {
        return ProjectSkill::query()
            ->where('project_id', $context->projectId())
            ->where('id', $skillId)
            ->firstOrFail();
    }

    public function asController(
        GetProjectSkillRequest $request,
        Project $project,
        string $skill_id,
        ProjectContext $context,
    ): ProjectSkillResource {
        return new ProjectSkillResource($this->handle($skill_id, $context));
    }
}
