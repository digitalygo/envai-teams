<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Chat;

use App\Models\Chat;
use App\Models\Workspace;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;
use Illuminate\Validation\Rule;

final class StoreChatRequest extends FormRequest
{
    public function authorize(): bool
    {
        $workspace = $this->route('workspace');

        return $workspace instanceof Workspace
            && Gate::allows('create', Chat::class)
            && Gate::allows('view', $workspace);
    }

    /**
     * @return array<string, array<int, mixed>>
     */
    public function rules(): array
    {
        return [
            'compaction_threshold' => ['sometimes', 'nullable', 'numeric:strict', 'gt:0', 'lte:1'],
            'title' => ['sometimes', 'nullable', 'string', 'max:255'],
            'team_id' => ['required', 'string', 'max:31', Rule::exists('teams', 'id')->where('project_id', app(ProjectContext::class)->projectId())->whereNull('deleted_at')],
            'workspace_id' => ['prohibited'],
            'project_id' => ['prohibited'],
            'created_by_user_id' => ['prohibited'],
            'user_id' => ['prohibited'],
        ];
    }
}
