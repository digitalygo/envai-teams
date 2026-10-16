<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\ChatAttachment;

final class DownloadChatAttachmentRequest extends ChatAttachmentRequest
{
    public function rules(): array
    {
        return ['kind' => ['required', 'in:original,derived']];
    }
}
