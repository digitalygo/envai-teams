<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Wiki;

use App\Services\Wiki\WikiMode;

final class GetSourceWikiRequest extends WikiRequest
{
    public function rules(): array
    {
        return [];
    }

    protected function surfaceAllowed(): bool
    {
        return WikiMode::any();
    }
}
