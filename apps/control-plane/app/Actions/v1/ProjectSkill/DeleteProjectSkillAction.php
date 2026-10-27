<?php

declare(strict_types=1);

namespace App\Actions\v1\ProjectSkill;

use App\Http\Requests\v1\ProjectSkill\DeleteProjectSkillRequest;
use App\Models\Project;
use App\Models\ProjectSkill;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Http\Response;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;

final class DeleteProjectSkillAction
{
    use AsAction;

    public function handle(string $skillId, ProjectContext $context): void
    {
        DB::transaction(function () use ($skillId, $context): void {
            $skill = ProjectSkill::query()
                ->where('project_id', $context->projectId())
                ->where('id', $skillId)
                ->lockForUpdate()
                ->firstOrFail();
            $skill->delete();
        });
    }

    public function asController(
        DeleteProjectSkillRequest $request,
        Project $project,
        string $skill_id,
        ProjectContext $context,
    ): Response {
        $this->handle($skill_id, $context);

        return response()->noContent();
    }
}
