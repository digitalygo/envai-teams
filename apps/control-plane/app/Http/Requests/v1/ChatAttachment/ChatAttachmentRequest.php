<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\ChatAttachment;

use App\Models\Chat;
use App\Models\ChatAttachment;
use App\Models\Workspace;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Foundation\Http\FormRequest;

abstract class ChatAttachmentRequest extends FormRequest
{
    public function authorize(): bool
    {
        $workspace = $this->route('workspace');
        $chat = $this->route('chat');
        $context = app(ProjectContext::class);
        if (! config('chat_attachments.enabled') || ! $workspace instanceof Workspace || ! $chat instanceof Chat || ! $context->isResolved() || $context->projectIdOrNull() !== $workspace->project_id || $chat->project_id !== $workspace->project_id || $chat->workspace_id !== $workspace->id) {
            abort(404);
        }
        if ($this->route('attachment_id') !== null) {
            $this->attachment();
        }

        return true;
    }

    public function attachment(): ChatAttachment
    {
        return ChatAttachment::query()->whereKey($this->route('attachment_id'))->where('project_id', $this->route('workspace')->project_id)->where('chat_id', $this->route('chat')->id)->where('workspace_id', $this->route('workspace')->id)->firstOrFail();
    }

    protected function prepareForValidation(): void
    {
        $this->merge(['idempotency_key' => $this->header('Idempotency-Key')]);
    }
}
