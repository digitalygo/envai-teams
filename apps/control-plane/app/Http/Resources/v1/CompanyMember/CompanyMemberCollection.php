<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\CompanyMember;

use Illuminate\Http\Resources\Json\ResourceCollection;

final class CompanyMemberCollection extends ResourceCollection
{
    public $collects = CompanyMemberResource::class;
}
