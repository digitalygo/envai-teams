<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Company;

use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\ResourceCollection;

final class UsageCollection extends ResourceCollection
{
    public function toArray(Request $request): array
    {
        return $this->collection->all();
    }
}
