<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\ChatAttachment;

use Illuminate\Foundation\Http\FormRequest;

final class ResolveChatAttachmentRequest extends FormRequest
{
    public function authorize(): bool
    {
        $token = (string) config('chat_attachments.service_token');

        return $token !== '' && hash_equals($token, (string) $this->bearerToken());
    }

    public function rules(): array
    {
        $content = $this->has('content');

        return ['native_tasks' => ['sometimes', 'boolean'], 'strict_model' => ['sometimes', 'boolean'], 'user_id' => ['required', 'string', 'max:40'], 'workspace_id' => ['required', 'string', 'max:40'], 'chat_id' => ['required', 'string', 'max:40'], 'message' => $content ? ['sometimes', 'string'] : ['required', 'string'], 'idempotency_key' => $content ? ['sometimes', 'string'] : ['required', 'string', 'max:255', 'regex:/^[\x21-\x7e]+$/D'], 'attachment_ids' => $content ? ['sometimes', 'array'] : ['present', 'array', 'max:'.config('chat_attachments.max_attachments')], 'attachment_ids.*' => ['required', 'string', 'max:40', 'distinct'], 'content' => ['sometimes', 'array'], 'content.input_id' => ['required_with:content', 'string', 'max:40'], 'content.attachment_id' => ['required_with:content', 'string', 'max:40'], 'content.revision' => ['required_with:content', 'integer', 'min:1'], 'content.sha256' => ['required_with:content', 'string', 'regex:/^[a-f0-9]{64}$/D'], 'content.bytes' => ['required_with:content', 'integer', 'min:0']];
    }
}
