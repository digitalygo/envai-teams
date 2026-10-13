<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Wiki;

final class StageSourceWikiRequest extends WikiRequest
{
    public function rules(): array
    {
        return ['file_id' => ['required', 'string', 'max:40']];
    }
}
