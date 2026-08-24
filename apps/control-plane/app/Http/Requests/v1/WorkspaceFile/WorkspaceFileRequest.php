<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\WorkspaceFile;

use App\Models\Workspace;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

abstract class WorkspaceFileRequest extends FormRequest
{
    /**
     * @return 'view'|'update'
     */
    abstract protected function ability(): string;

    public function authorize(): bool
    {
        $workspace = $this->route('workspace');

        if (! $workspace instanceof Workspace) {
            return false;
        }

        return Gate::allows($this->ability(), $workspace);
    }
}
