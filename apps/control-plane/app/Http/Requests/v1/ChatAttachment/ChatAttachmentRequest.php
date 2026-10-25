<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\ChatAttachment;

use App\Models\Chat;
use App\Models\ChatAttachment;
use App\Models\Workspace;
use Illuminate\Foundation\Http\FormRequest;

abstract class ChatAttachmentRequest extends FormRequest
{
    public function authorize(): bool
    {
        $workspace = $this->route('workspace');
        $chat = $this->route('chat');
        if (! config('chat_attachments.enabled') || ! $workspace instanceof Workspace || ! $chat instanceof Chat || $workspace->user_id !== $this->user()?->getAuthIdentifier() || $chat->workspace_id !== $workspace->id || $chat->user_id !== $workspace->user_id) {
            abort(404);
        }
        if ($this->route('attachment_id') !== null) {
            $this->attachment();
        }

        return true;
    }

    public function attachment(): ChatAttachment
    {
        return ChatAttachment::query()->whereKey($this->route('attachment_id'))->where('chat_id', $this->route('chat')->id)->where('workspace_id', $this->route('workspace')->id)->where('user_id', $this->user()->getAuthIdentifier())->firstOrFail();
    }

    protected function prepareForValidation(): void
    {
        $this->merge(['idempotency_key' => $this->header('Idempotency-Key')]);
    }
}
