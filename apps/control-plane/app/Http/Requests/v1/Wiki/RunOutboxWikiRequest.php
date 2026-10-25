<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Wiki;

final class RunOutboxWikiRequest extends WikiRequest
{
    public function rules(): array
    {
        return ['webhook_url' => ['required', 'string', 'max:4096'], 'idempotency_key' => ['required', 'string', 'max:255', 'regex:/^[\x21-\x7e]+$/D']];
    }
}
