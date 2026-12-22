<?php

declare(strict_types=1);

namespace App\Actions\v1\ProjectSkill;

use App\Http\Requests\v1\ProjectSkill\StoreProjectSkillRequest;
use App\Http\Resources\v1\ProjectSkill\ProjectSkillResource;
use App\Models\ProjectSkill;
use App\Rules\SkillDescription;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class StoreProjectSkillAction
{
    use AsAction;

    public function handle(Collection $data, ProjectContext $context): ProjectSkill
    {
        SkillDescription::requireValid($data->get('description'));

        $skill = new ProjectSkill($data->only([
            'name',
            'description',
            'content',
        ])->all());
        $skill->forceFill([
            'project_id' => $context->projectId(),
            'created_by_user_id' => $context->actorUserId(),
        ])->save();

        return $skill;
    }

    public function asController(StoreProjectSkillRequest $request, ProjectContext $context): JsonResponse
    {
        return (new ProjectSkillResource($this->handle(collect($request->validated()), $context)))
            ->response()
            ->setStatusCode(201);
    }
}
