<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\ProjectMember;

use Illuminate\Http\Resources\Json\ResourceCollection;

final class ProjectMemberCollection extends ResourceCollection
{
    public $collects = ProjectMemberResource::class;
}
