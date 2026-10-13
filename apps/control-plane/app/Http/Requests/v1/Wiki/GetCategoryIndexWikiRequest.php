<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Wiki;

final class GetCategoryIndexWikiRequest extends WikiRequest
{
    public function rules(): array
    {
        return ['type' => ['nullable', 'in:raw,artifact'], 'from' => ['sometimes', 'integer', 'min:1'], 'to' => ['sometimes', 'integer', 'min:1'], 'all' => ['sometimes', 'in:true,false,1,0'], 'catalog_revision' => ['sometimes', 'integer', 'min:0']];
    }
}
