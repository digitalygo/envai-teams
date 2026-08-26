<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\WorkspaceTool;

use App\Models\WorkspaceTool;
use Closure;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class UpdateWorkspaceToolRequest extends FormRequest
{
    public function authorize(): bool
    {
        $tool = $this->route('tool');

        return $tool instanceof WorkspaceTool && Gate::allows('update', $tool);
    }

    /**
     * @return array<string, array<int, mixed>>
     */
    public function rules(): array
    {
        return [
            'name' => ['prohibited'],
            'kind' => ['prohibited'],
            'description' => ['sometimes', 'nullable', 'string', 'max:65535'],
            'parameters' => [
                'sometimes',
                'array',
                static function (string $attribute, mixed $value, Closure $fail): void {
                    if (($value['type'] ?? null) !== 'object') {
                        $fail('The :attribute.type must be object.');
                    }
                },
            ],
            'timeout_seconds' => ['sometimes', 'integer', 'min:1', 'max:600'],
            'workspace_id' => ['prohibited'],
            'user_id' => ['prohibited'],
        ];
    }
}
