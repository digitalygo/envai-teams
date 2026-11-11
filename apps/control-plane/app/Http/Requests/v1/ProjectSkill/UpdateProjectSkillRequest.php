<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\ProjectSkill;

use App\Models\ProjectSkill;
use App\Services\Tenancy\ProjectContext;
use Closure;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;
use Illuminate\Validation\Rule;

final class UpdateProjectSkillRequest extends FormRequest
{
    public function authorize(): bool
    {
        $skill = new ProjectSkill;
        $skill->forceFill([
            'project_id' => app(ProjectContext::class)->projectId(),
        ]);

        return Gate::allows('update', $skill);
    }

    public function rules(): array
    {
        return [
            'name' => [
                'sometimes',
                'required',
                'string',
                'max:64',
                'regex:/\A[a-z][a-z0-9_-]{0,63}\z/D',
                Rule::notIn(ProjectSkill::RESERVED_NAMES),
                Rule::unique('project_skills', 'name')
                    ->where('project_id', app(ProjectContext::class)->projectId())
                    ->ignore($this->route('skill_id'), 'id'),
            ],
            'description' => [
                'sometimes',
                'nullable',
                'string',
                'max:65535',
                static function (string $attribute, mixed $value, Closure $fail): void {
                    if (is_string($value) && str_contains($value, "\0")) {
                        $fail('The :attribute must not contain NUL bytes.');
                    }
                },
            ],
            'content' => [
                'sometimes',
                'required',
                'string',
                'max:65535',
                static function (string $attribute, mixed $value, Closure $fail): void {
                    if (! is_string($value)) {
                        return;
                    }

                    if (! mb_check_encoding($value, 'UTF-8') || str_contains($value, "\0") || preg_match('/\S/u', $value) !== 1) {
                        $fail('The :attribute must be non-blank UTF-8 Markdown without NUL bytes.');
                    }
                },
            ],
            'id' => ['prohibited'],
            'project_id' => ['prohibited'],
            'created_by_user_id' => ['prohibited'],
            'user_id' => ['prohibited'],
            'workspace_id' => ['prohibited'],
            'company_id' => ['prohibited'],
            'created_at' => ['prohibited'],
            'updated_at' => ['prohibited'],
        ];
    }

    public function messages(): array
    {
        return [
            'name.not_in' => 'The name is reserved.',
        ];
    }
}
