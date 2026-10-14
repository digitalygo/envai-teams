<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\ChatCron;

use App\Models\ChatCron;
use App\Models\Workspace;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

final class DeleteChatCronRequest extends FormRequest
{
    public function authorize(): bool
    {
        $cron = $this->route('cron');
        $workspace = $this->route('workspace');
        $user = $this->user();

        if (! $cron instanceof ChatCron || ! $workspace instanceof Workspace || $user === null) {
            return false;
        }

        if ($cron->user_id !== $user->getKey() || $cron->workspace_id !== $workspace->getKey()) {
            throw new NotFoundHttpException;
        }

        return Gate::allows('delete', $cron);
    }

    public function rules(): array
    {
        return [];
    }
}
