<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Chat;

use App\Models\Chat;
use App\Models\Workspace;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class DeleteChatRequest extends FormRequest
{
    public function authorize(): bool
    {
        $workspace = $this->route('workspace');
        $chat = $this->route('chat');

        return $workspace instanceof Workspace
            && $chat instanceof Chat
            && $chat->workspace_id === $workspace->getKey()
            && Gate::allows('delete', $chat);
    }

    public function rules(): array
    {
        return [
            'id' => ['prohibited'],
            'title' => ['prohibited'],
            'team_id' => ['prohibited'],
            'workspace_id' => ['prohibited'],
            'project_id' => ['prohibited'],
        ];
    }
}
