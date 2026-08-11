<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Chat;

use App\Models\Chat;
use App\Models\Workspace;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class StoreChatRequest extends FormRequest
{
    public function authorize(): bool
    {
        $workspace = $this->route('workspace');

        return $workspace instanceof Workspace
            && Gate::allows('create', Chat::class)
            && Gate::allows('view', $workspace);
    }

    /**
     * @return array<string, array<int, string>>
     */
    public function rules(): array
    {
        return [
            'team_id' => ['nullable', 'string', 'max:31'],
            'workspace_id' => ['prohibited'],
            'user_id' => ['prohibited'],
        ];
    }
}
