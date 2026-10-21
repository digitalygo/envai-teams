<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Project;

use App\Models\Project;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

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
            'from' => ['sometimes', 'date_format:Y-m-d'],
            'to' => ['sometimes', 'date_format:Y-m-d'],
            'chat_id' => ['sometimes', 'string', 'max:30'],
            'api_key_id' => ['sometimes', 'string', 'max:30'],
            'type' => ['sometimes', 'string', 'max:80'],
            'per_page' => ['sometimes', 'integer', 'min:1'],
            'page' => ['sometimes', 'integer', 'min:1'],
        ];
    }
}
