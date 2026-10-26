<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\ChatCron;

use App\Models\ChatCron;
use App\Models\Workspace;
use App\Services\ChatCron\Enums\ChatCronStatus;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;
use Illuminate\Validation\Rule;

final class IndexChatCronRequest extends FormRequest
{
    public function authorize(): bool
    {
        $workspace = $this->route('workspace');

        return $workspace instanceof Workspace
            && Gate::allows('viewAny', ChatCron::class)
            && Gate::allows('view', $workspace);
    }

    public function rules(): array
    {
        return [
            'origin_chat_id' => ['sometimes', 'string', 'max:30'],
            'status' => ['sometimes', 'string', Rule::in([ChatCronStatus::Active->value, ChatCronStatus::Completed->value])],
            'workspace_id' => ['prohibited'],
            'project_id' => ['prohibited'],
            'api_key_id' => ['prohibited'],
            'user_id' => ['prohibited'],
        ];
    }
}
