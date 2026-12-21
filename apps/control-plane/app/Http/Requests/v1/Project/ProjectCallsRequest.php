<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Project;

use App\Models\ApiKey;
use App\Models\Project;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;
use Illuminate\Validation\Rule;

final class ProjectCallsRequest extends FormRequest
{
    public function authorize(): bool
    {
        $project = $this->route('project');

        return $project instanceof Project && Gate::allows('view', $project);
    }

    public function rules(): array
    {
        $notFacets = Rule::prohibitedIf(fn (): bool => $this->input('view') === 'filters');
        $list = ['sometimes', 'array', 'list', 'min:1', 'max:50', $notFacets];

        return [
            'view' => ['sometimes', 'in:filters,analytics'],
            'from' => ['sometimes', 'date_format:Y-m-d'],
            'to' => ['sometimes', 'date_format:Y-m-d'],
            'models' => $list,
            'models.*' => ['required', 'string', 'max:255', 'distinct'],
            'providers' => $list,
            'providers.*' => ['required', 'string', 'max:80', 'distinct'],
            'api_key_ids' => $list,
            'api_key_ids.*' => ['required', 'string', 'regex:'.ApiKey::prefixRegex(), 'distinct'],
            'cursor' => ['sometimes', 'string', 'max:250', 'regex:/^[A-Za-z0-9_-]+$/D', Rule::prohibitedIf(fn (): bool => in_array($this->input('view'), ['filters', 'analytics'], true))],
        ];
    }
}
