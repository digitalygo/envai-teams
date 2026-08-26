<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\WorkspaceTool;

use App\Models\Workspace;
use App\Models\WorkspaceTool;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class IndexWorkspaceToolRequest extends FormRequest
{
    public function authorize(): bool
    {
        $workspace = $this->route('workspace');

        return $workspace instanceof Workspace
            && Gate::allows('viewAny', WorkspaceTool::class)
            && Gate::allows('view', $workspace);
    }

    /**
     * @return array<string, array<int, string>>
     */
    public function rules(): array
    {
        return [];
    }
}
