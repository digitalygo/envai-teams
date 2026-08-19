<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Completion;

use App\Models\Chat;
use App\Models\Completion;
use App\Models\Workspace;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class IndexCompletionRequest extends FormRequest
{
    public function authorize(): bool
    {
        $workspace = $this->route('workspace');
        $chat = $this->route('chat');

        return $workspace instanceof Workspace
            && $chat instanceof Chat
            && Gate::allows('view', $workspace)
            && Gate::allows('view', $chat)
            && Gate::allows('viewAny', Completion::class);
    }

    /**
     * @return array<string, array<int, string>>
     */
    public function rules(): array
    {
        return [
            'status' => ['sometimes', 'string', 'in:running,succeeded,failed,canceled'],
            'model_orchestrator' => ['sometimes', 'string', 'max:255'],
            'started_at' => ['sometimes', 'array'],
            'started_at.from' => ['sometimes', 'date'],
            'started_at.to' => ['sometimes', 'date'],
            'per_page' => ['sometimes', 'integer', 'min:1', 'max:100'],
        ];
    }
}
