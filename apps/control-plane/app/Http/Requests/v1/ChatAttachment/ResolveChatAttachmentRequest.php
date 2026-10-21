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
        return ['project_id' => ['required', 'string', 'max:30'], 'api_key_id' => ['required', 'string', 'max:30'], 'workspace_id' => ['required', 'string', 'max:40'], 'chat_id' => ['required', 'string', 'max:40'], 'message' => ['required', 'string'], 'idempotency_key' => ['required', 'string', 'max:255', 'regex:/^[\x21-\x7e]+$/D'], 'attachment_ids' => ['present', 'array', 'max:'.config('chat_attachments.max_attachments')], 'attachment_ids.*' => ['required', 'string', 'max:40', 'distinct']];
    }
}
