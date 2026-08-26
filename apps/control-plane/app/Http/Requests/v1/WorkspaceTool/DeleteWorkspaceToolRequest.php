<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\WorkspaceTool;

use App\Models\WorkspaceTool;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class DeleteWorkspaceToolRequest extends FormRequest
{
    public function authorize(): bool
    {
        $tool = $this->route('tool');

        return $tool instanceof WorkspaceTool && Gate::allows('delete', $tool);
    }

    /**
     * @return array<string, array<int, string>>
     */
    public function rules(): array
    {
        return [];
    }
}
