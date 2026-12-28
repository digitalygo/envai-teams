<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Chat;

use App\Models\Chat;
use App\Models\Workspace;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class UpdateChatRequest extends FormRequest
{
    public function authorize(): bool
    {
        $workspace = $this->route('workspace');
        $chat = $this->route('chat');

        return $workspace instanceof Workspace
            && $chat instanceof Chat
            && $chat->workspace_id === $workspace->getKey()
            && Gate::allows('update', $chat);
    }

    public function rules(): array
    {
        return [
            'compaction_threshold' => ['sometimes', 'nullable', 'numeric:strict', 'gt:0', 'lte:1'],
            'title' => ['sometimes', 'nullable', 'string', 'max:255'],
            'team_id' => ['prohibited'],
            'workspace_id' => ['prohibited'],
            'project_id' => ['prohibited'],
            'created_by_user_id' => ['prohibited'],
            'user_id' => ['prohibited'],
            'id' => ['prohibited'],
            'created_at' => ['prohibited'],
            'updated_at' => ['prohibited'],
            'deleted_at' => ['prohibited'],
        ];
    }
}
