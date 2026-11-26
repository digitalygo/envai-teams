<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Workspace;

use App\Models\Workspace;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class DeleteWorkspaceRequest extends FormRequest
{
    public function authorize(): bool
    {
        $workspace = $this->route('workspace');

        return $workspace instanceof Workspace && Gate::allows('delete', $workspace);
    }

    public function rules(): array
    {
        return [
            'id' => ['prohibited'],
            'project_id' => ['prohibited'],
            'name' => ['prohibited'],
            'metadata' => ['prohibited'],
        ];
    }
}
