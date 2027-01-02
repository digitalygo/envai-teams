<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Agent;

use App\Models\AgentDefinition;
use App\Rules\AvailableCatalogModel;
use App\Rules\ClientTurnContextProfile;
use App\Rules\ForbiddenConfigKey;
use App\Rules\RequiredWithAnyUpdatableField;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;
use Illuminate\Validation\Rule;

final class UpdateAgentRequest extends FormRequest
{
    private const UPDATABLE_FIELDS = 'name,description,system_prompt,model,mode,tools_enabled,external_tools_enabled,permissions,can_write_knowledge,can_write_skills,config';

    public function authorize(): bool
    {
        $agent = $this->route('agent');

        return $agent instanceof AgentDefinition && Gate::allows('update', $agent);
    }

    /**
     * @return array<string, array<int, mixed>>
     */
    public function rules(): array
    {
        $projectId = app(ProjectContext::class)->projectId();
        $agent = $this->route('agent');
        $gate = new RequiredWithAnyUpdatableField(fn (): bool => $this->hasUpdatableField());

        return [
            'name' => [$gate, 'string', 'min:1', 'max:255', Rule::unique('agent_definitions', 'name')->where('project_id', $projectId)->ignore($agent)],
            'description' => [$gate, 'nullable', 'string', 'max:65535'],
            'system_prompt' => ClientTurnContextProfile::present($agent?->config) ? [$gate, 'nullable', 'string'] : [$gate, 'string'],
            'model' => [$gate, 'nullable', 'string', 'max:255', new AvailableCatalogModel],
            'mode' => [$gate, Rule::in(['primary', 'subagent'])],
            'tools_enabled' => ['sometimes', 'array'],
            'tools_enabled.*' => ['array'],
            'tools_enabled.*.name' => ['required', 'string', 'max:255'],
            'external_tools_enabled' => ['sometimes', 'array'],
            'external_tools_enabled.*' => ['array'],
            'external_tools_enabled.*.name' => ['required', 'string', 'max:255'],
            'permissions' => ['sometimes', 'array'],
            'can_write_knowledge' => ['sometimes', 'boolean'],
            'can_write_skills' => ['sometimes', 'boolean'],
            'config' => ['sometimes', 'array', new ForbiddenConfigKey('max_tokens')],
            'project_id' => ['prohibited'],
            'created_by_user_id' => ['prohibited'],
            'user_id' => ['prohibited'],
        ];
    }

    private function hasUpdatableField(): bool
    {
        return collect(explode(',', self::UPDATABLE_FIELDS))
            ->contains(fn (string $field): bool => $this->exists($field));
    }
}
