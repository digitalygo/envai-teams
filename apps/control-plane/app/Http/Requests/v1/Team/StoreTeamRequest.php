<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Team;

use App\Models\Team;
use App\Rules\PrimaryAgentInProject;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;
use Illuminate\Validation\Rule;
use Illuminate\Validation\Validator;

final class StoreTeamRequest extends FormRequest
{
    public function authorize(): bool
    {
        return Gate::allows('create', Team::class);
    }

    /**
     * @return array<string, array<int, mixed>>
     */
    public function rules(): array
    {
        $projectId = app(ProjectContext::class)->projectId();

        return [
            'name' => ['required', 'string', 'max:255', Rule::unique('teams', 'name')->where('project_id', $projectId)],
            'description' => ['nullable', 'string', 'max:65535'],
            'orchestrator_id' => ['required', 'string', new PrimaryAgentInProject(app(ProjectContext::class))],
            'members' => ['sometimes', 'array'],
            'members.*' => ['array'],
            'members.*.agent_definition_id' => ['required', 'string', 'distinct', Rule::exists('agent_definitions', 'id')->where('project_id', $projectId)->whereNull('deleted_at')],
            'members.*.role' => ['nullable', 'string', 'max:255'],
            'members.*.position' => ['prohibited'],
            'members.*.project_id' => ['prohibited'],
            'members.*.user_id' => ['prohibited'],
            'project_id' => ['prohibited'],
            'created_by_user_id' => ['prohibited'],
            'user_id' => ['prohibited'],
        ];
    }

    /**
     * @return array<int, Closure(Validator): void>
     */
    public function after(): array
    {
        return [
            function (Validator $validator): void {
                $orchestratorId = $this->input('orchestrator_id');

                if ($orchestratorId === null) {
                    return;
                }

                foreach ((array) $this->input('members', []) as $index => $member) {
                    if (($member['agent_definition_id'] ?? null) === $orchestratorId) {
                        $validator->errors()->add(
                            "members.{$index}.agent_definition_id",
                            'The member agent definition cannot be the team orchestrator.',
                        );
                    }
                }
            },
        ];
    }
}
