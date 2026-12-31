<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\ProjectTool;

use App\Models\ProjectTool;
use App\Services\ProjectToolPIIPolicy;
use App\Services\Tenancy\ProjectContext;
use Closure;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;
use Illuminate\Validation\Rule;

final class StoreProjectToolRequest extends FormRequest
{
    private const RESERVED_NAMES = [
        'read',
        'list',
        'stat',
        'write',
        'delete_file',
        'execute',
        'wiki_read',
        'wiki_read_source_pii',
        'wiki_read_artifact_pii',
        'wiki_ls',
        'wiki_write',
        'skill_read',
        'skill_list',
        'skill_write',
        'exa_search',
        'exa_contents',
        'calculator',
        'convert_units',
        'set_chat_title',
        'delegate_task',
        'cron',
    ];

    public function authorize(): bool
    {
        return Gate::allows('create', ProjectTool::class);
    }

    public function rules(): array
    {
        return [
            'name' => [
                'required',
                'string',
                'max:255',
                'regex:/^[a-z][a-z0-9_]{0,254}$/',
                Rule::notIn(self::RESERVED_NAMES),
                Rule::unique('project_tools', 'name')->where('project_id', app(ProjectContext::class)->projectId()),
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

    public function messages(): array
    {
        return [
            'name.not_in' => 'The name is a reserved tool name.',
        ];
    }
}
