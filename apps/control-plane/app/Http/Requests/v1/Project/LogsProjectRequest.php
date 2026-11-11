<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Project;

use App\Models\Project;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;
use Illuminate\Validation\Rule;
use Illuminate\Validation\Rules\ProhibitedIf;
use Illuminate\Validation\Validator;

final class LogsProjectRequest extends FormRequest
{
    public function authorize(): bool
    {
        $project = $this->route('project');

        if (! $project instanceof Project) {
            return false;
        }

        $context = app(ProjectContext::class);

        if (! $context->isResolved()) {
            return false;
        }

        if ($context->isProjectKey()) {
            return $project->getKey() === $context->projectId();
        }

        return Gate::allows('view', $project);
    }

    public function rules(): array
    {
        return [
            'view' => ['sometimes', 'string', 'in:events,analytics,filters'],
            'from' => ['sometimes', 'date_format:Y-m-d'],
            'to' => ['sometimes', 'date_format:Y-m-d'],
            'chat_id' => ['sometimes', 'string', 'max:30'],
            'api_key_id' => [
                'sometimes',
                Rule::prohibitedIf(fn (): bool => $this->has('api_key_ids')),
                'string',
                'max:30',
            ],
            'api_key_ids' => [
                'sometimes',
                'array',
                'list',
                'min:1',
                'max:50',
                $this->prohibitedFor('analytics'),
                Rule::prohibitedIf(fn (): bool => $this->has('api_key_id')),
            ],
            'api_key_ids.*' => ['required', 'string', 'min:1', 'max:30', 'distinct'],
            'workspace_ids' => [
                'sometimes',
                'array',
                'list',
                'min:1',
                'max:50',
                $this->prohibitedFor('analytics'),
            ],
            'workspace_ids.*' => ['required', 'string', 'min:1', 'max:30', 'distinct'],
            'type' => [
                'sometimes',
                'string',
                'max:80',
                $this->prohibitedFor('analytics'),
                Rule::prohibitedIf(fn (): bool => $this->has('types')),
            ],
            'types' => [
                'sometimes',
                'array',
                'list',
                'min:1',
                'max:50',
                $this->prohibitedFor('analytics'),
                Rule::prohibitedIf(fn (): bool => $this->has('type')),
            ],
            'types.*' => ['required', 'string', 'min:1', 'max:80', 'distinct'],
            'per_page' => ['sometimes', $this->prohibitedFor('analytics'), 'integer', 'min:1'],
            'page' => ['sometimes', $this->prohibitedFor('analytics'), 'integer', 'min:1'],
        ];
    }

    public function after(): array
    {
        return [
            function (Validator $validator): void {
                if ($this->input('view') !== 'filters') {
                    return;
                }

                foreach (['type', 'api_key_id', 'chat_id', 'types', 'workspace_ids', 'api_key_ids', 'page', 'per_page'] as $field) {
                    if ($this->has($field)) {
                        $validator->errors()->add($field, 'The '.$field.' field is prohibited for the filters view.');
                    }
                }
            },
        ];
    }

    private function prohibitedFor(string ...$views): ProhibitedIf
    {
        return Rule::prohibitedIf(fn (): bool => in_array($this->input('view'), $views, true));
    }
}
