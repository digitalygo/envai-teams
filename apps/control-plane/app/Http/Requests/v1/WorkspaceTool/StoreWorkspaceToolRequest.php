<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\WorkspaceTool;

use App\Models\Workspace;
use App\Models\WorkspaceTool;
use Closure;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;
use Illuminate\Validation\Rule;

final class StoreWorkspaceToolRequest extends FormRequest
{
    /**
     * @var list<string>
     */
    private const RESERVED_NAMES = [
        'read',
        'list',
        'stat',
        'write',
        'execute',
        'wiki_read',
        'wiki_ls',
        'wiki_write',
        'skill_read',
        'skill_list',
        'skill_write',
        'exa_search',
        'exa_contents',
        'calculator',
        'convert_units',
        'delegate_task',
    ];

    public function authorize(): bool
    {
        $workspace = $this->route('workspace');

        return $workspace instanceof Workspace
            && Gate::allows('create', WorkspaceTool::class)
            && Gate::allows('view', $workspace);
    }

    /**
     * @return array<string, array<int, mixed>>
     */
    public function rules(): array
    {
        $workspace = $this->route('workspace');

        return [
            'name' => [
                'required',
                'string',
                'max:255',
                'regex:/^[a-z][a-z0-9_]{0,254}$/',
                Rule::notIn(self::RESERVED_NAMES),
                Rule::unique('workspace_tools', 'name')->where('workspace_id', $workspace?->getKey()),
            ],
            'kind' => ['sometimes', Rule::in(['client'])],
            'description' => ['nullable', 'string', 'max:65535'],
            'parameters' => [
                'required',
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

    /**
     * @return array<string, string>
     */
    public function messages(): array
    {
        return [
            'name.not_in' => 'The name is a reserved tool name.',
        ];
    }
}
