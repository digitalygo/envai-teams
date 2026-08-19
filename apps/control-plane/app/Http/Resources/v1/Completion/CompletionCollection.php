<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Completion;

use Illuminate\Http\Resources\Json\ResourceCollection;

final class CompletionCollection extends ResourceCollection
{
    public $collects = CompletionResource::class;
}
