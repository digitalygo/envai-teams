<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Agent;

use App\Models\AgentDefinition;
use App\Rules\AvailableCatalogModel;
use App\Rules\ClientTurnContextProfile;
use App\Rules\ForbiddenConfigKey;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;
use Illuminate\Validation\Rule;

final class StoreAgentRequest extends FormRequest
{
    public function authorize(): bool
    {
        return Gate::allows('create', AgentDefinition::class);
    }

    /**
     * @return array<string, array<int, mixed>>
     */
    public function rules(): array
    {
        $projectId = app(ProjectContext::class)->projectId();

        return [
            'name' => ['required', 'string', 'max:255', Rule::unique('agent_definitions', 'name')->where('project_id', $projectId)],
            'description' => ['nullable', 'string', 'max:65535'],
            'system_prompt' => ClientTurnContextProfile::present($this->input('config')) ? ['present', 'nullable', 'string'] : ['required', 'string'],
            'model' => ['nullable', 'string', 'max:255', new AvailableCatalogModel],
            'mode' => ['required', Rule::in(['primary', 'subagent'])],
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
}
