<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Workspace;

use App\Models\Workspace;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class IndexWorkspaceRequest extends FormRequest
{
    public function authorize(): bool
    {
        return Gate::allows('viewAny', Workspace::class);
    }

    /**
     * @return array<string, array<int, string>>
     */
    public function rules(): array
    {
        return [];
    }
}
