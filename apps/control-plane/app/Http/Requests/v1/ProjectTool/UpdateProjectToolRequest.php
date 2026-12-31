<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\ProjectTool;

use App\Models\ProjectTool;
use App\Services\ProjectToolPIIPolicy;
use Closure;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class UpdateProjectToolRequest extends FormRequest
{
    public function authorize(): bool
    {
        $tool = $this->route('tool');

        return $tool instanceof ProjectTool && Gate::allows('update', $tool);
    }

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
            'pii' => ['sometimes', 'array', static function (string $attribute, mixed $value, Closure $fail): void {
                if (! ProjectToolPIIPolicy::valid($value)) {
                    $fail('Invalid tool PII policy.');
                }
            }],
            'timeout_seconds' => ['sometimes', 'integer', 'min:1', 'max:600'],
            'workspace_id' => ['prohibited'],
            'project_id' => ['prohibited'],
            'created_by_user_id' => ['prohibited'],
            'user_id' => ['prohibited'],
        ];
    }
}
