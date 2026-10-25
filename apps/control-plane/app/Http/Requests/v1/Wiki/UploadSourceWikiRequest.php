<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Wiki;

final class UploadSourceWikiRequest extends WikiRequest
{
    public function rules(): array
    {
        return ['file' => ['required', 'file'], 'idempotency_key' => ['required', 'string', 'max:255', 'regex:/^[\x21-\x7e]+$/D'], 'processing' => ['sometimes', 'string', 'in:convert,original']];
    }
}
