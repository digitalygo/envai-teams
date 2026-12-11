<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\ChatAttachment;

use Illuminate\Foundation\Http\FormRequest;

final class ResolveChatAttachmentRequest extends FormRequest
{
    public function authorize(): bool
    {
        $token = (string) config('chat_attachments.service_token');
        $bearer = (string) $this->bearerToken();
        $projectKeyPrefix = (string) config('envai.api_keys.token_prefix', 'envai_sk_');

        return $token !== '' && ! str_starts_with($bearer, $projectKeyPrefix) && hash_equals($token, $bearer);
    }

    public function rules(): array
    {
        $content = $this->has('content');

        return [
            'native_tasks' => ['sometimes', 'boolean'],
            'strict_model' => ['sometimes', 'boolean'],
            'model' => $content ? ['prohibited'] : ['sometimes', 'string', 'min:1', 'regex:/^\S(?:.*\S)?$/D'],
            'project_id' => ['required', 'string', 'max:30'],
            'api_key_id' => ['required', 'string', 'max:30'],
            'workspace_id' => ['required', 'string', 'max:40'],
            'chat_id' => ['required', 'string', 'max:40'],
            'user_id' => ['prohibited'],
            'message' => $content ? ['prohibited'] : ['required', 'string'],
            'idempotency_key' => $content ? ['prohibited'] : ['required', 'string', 'max:255', 'regex:/^[\x21-\x7e]+$/D'],
            'attachment_ids' => $content ? ['prohibited'] : ['present', 'array', 'max:'.config('chat_attachments.max_attachments')],
            'attachment_ids.*' => ['required', 'string', 'max:40', 'distinct'],
            'content' => ['sometimes', 'array:input_id,attachment_id,revision,sha256,bytes'],
            'content.input_id' => ['required_with:content', 'string', 'max:40'],
            'content.attachment_id' => ['required_with:content', 'string', 'max:40'],
            'content.revision' => ['required_with:content', 'integer', 'min:1'],
            'content.sha256' => ['required_with:content', 'string', 'regex:/^[a-f0-9]{64}$/D'],
            'content.bytes' => ['required_with:content', 'integer', 'min:0'],
        ];
    }
}
