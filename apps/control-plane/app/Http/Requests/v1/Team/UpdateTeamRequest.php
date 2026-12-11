<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Team;

use App\Models\Team;
use App\Rules\PrimaryAgentInProject;
use App\Rules\RequiredWithAnyUpdatableField;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;
use Illuminate\Validation\Rule;
use Illuminate\Validation\Validator;

final class UpdateTeamRequest extends FormRequest
{
    private const UPDATABLE_FIELDS = 'name,description,orchestrator_id,members';

    public function authorize(): bool
    {
        $team = $this->route('team');

        return $team instanceof Team && Gate::allows('update', $team);
    }

    /**
     * @return array<string, array<int, mixed>>
     */
    public function rules(): array
    {
        $projectId = app(ProjectContext::class)->projectId();
        $team = $this->route('team');
        $gate = new RequiredWithAnyUpdatableField(fn (): bool => $this->hasUpdatableField());

        return [
            'name' => [$gate, 'string', 'min:1', 'max:255', Rule::unique('teams', 'name')->where('project_id', $projectId)->ignore($team)],
            'description' => [$gate, 'nullable', 'string', 'max:65535'],
            'orchestrator_id' => [$gate, 'string', new PrimaryAgentInProject(app(ProjectContext::class))],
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
                $team = $this->route('team');
                $orchestratorId = $this->input('orchestrator_id', $team->orchestrator_id);

                if (! $this->has('members')) {
                    if ($team->members()->pluck('agent_definition_id')->contains($orchestratorId)) {
                        $validator->errors()->add(
                            'orchestrator_id',
                            'The orchestrator agent definition cannot be a member of the team.',
                        );
                    }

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

    private function hasUpdatableField(): bool
    {
        return collect(explode(',', self::UPDATABLE_FIELDS))
            ->contains(fn (string $field): bool => $this->exists($field));
    }
}
