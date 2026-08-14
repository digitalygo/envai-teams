<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\ApiKey;

use Illuminate\Http\Resources\Json\ResourceCollection;

final class ApiKeyCollection extends ResourceCollection
{
    public $collects = ApiKeyResource::class;
}
