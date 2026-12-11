<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\ProjectSkill;

use App\Models\ProjectSkill;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class DeleteProjectSkillRequest extends FormRequest
{
    public function authorize(): bool
    {
        $skill = new ProjectSkill;
        $skill->forceFill([
            'project_id' => app(ProjectContext::class)->projectId(),
        ]);

        return Gate::allows('delete', $skill);
    }

    public function rules(): array
    {
        return [];
    }
}
