<?php

declare(strict_types=1);

namespace App\Actions\v1\ProjectSkill;

use App\Http\Requests\v1\ProjectSkill\UpdateProjectSkillRequest;
use App\Http\Resources\v1\ProjectSkill\ProjectSkillResource;
use App\Models\Project;
use App\Models\ProjectSkill;
use App\Rules\SkillDescription;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class UpdateProjectSkillAction
{
    use AsAction;

    public function handle(Collection $data, string $skillId, ProjectContext $context): ProjectSkill
    {
        $skill = ProjectSkill::query()
            ->where('project_id', $context->projectId())
            ->where('id', $skillId)
            ->firstOrFail();
        SkillDescription::requireValid($data->has('description') ? $data->get('description') : $skill->description);
        $skill->update($data->only([
            'name',
            'description',
            'content',
        ])->all());

        return $skill;
    }

    public function asController(
        UpdateProjectSkillRequest $request,
        Project $project,
        string $skill_id,
        ProjectContext $context,
    ): ProjectSkillResource {
        return new ProjectSkillResource($this->handle(collect($request->validated()), $skill_id, $context));
    }
}
