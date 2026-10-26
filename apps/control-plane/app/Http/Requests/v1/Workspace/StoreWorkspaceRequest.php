<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Workspace;

use App\Models\Workspace;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class StoreWorkspaceRequest extends FormRequest
{
    public function authorize(): bool
    {
        return Gate::allows('create', Workspace::class);
    }

    /**
     * @return array<string, array<int, string>>
     */
    public function rules(): array
    {
        return [
            'name' => ['required', 'string', 'max:255'],
            'metadata' => ['sometimes', 'array'],
            'team_id' => ['prohibited'],
            'project_id' => ['prohibited'],
            'created_by_user_id' => ['prohibited'],
            'user_id' => ['prohibited'],
        ];
    }
}
