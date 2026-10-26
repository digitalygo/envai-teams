<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Company;

use Illuminate\Http\Resources\Json\ResourceCollection;

final class CompanyCollection extends ResourceCollection
{
    public $collects = CompanyResource::class;
}
