<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Chat;

use App\Models\Chat;
use App\Models\Workspace;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;
use Illuminate\Validation\Rule;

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
     * @return array<string, array<int, mixed>>
     */
    public function rules(): array
    {
        $user = $this->user();

        return [
            'team_id' => ['required', 'string', 'max:31', Rule::exists('teams', 'id')->where('user_id', $user->getKey())],
            'workspace_id' => ['prohibited'],
            'user_id' => ['prohibited'],
        ];
    }
}
