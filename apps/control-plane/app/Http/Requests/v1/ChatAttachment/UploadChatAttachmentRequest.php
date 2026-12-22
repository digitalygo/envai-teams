<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\ChatAttachment;

final class UploadChatAttachmentRequest extends ChatAttachmentRequest
{
    public function rules(): array
    {
        return ['idempotency_key' => ['required', 'string', 'max:255', 'regex:/^[\x21-\x7e]+$/D'], 'file' => ['required', 'file'], 'mode' => ['sometimes', 'in:native,protected_text']];
    }
}
