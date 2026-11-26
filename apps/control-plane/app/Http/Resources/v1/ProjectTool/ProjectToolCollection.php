<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\ProjectTool;

use Illuminate\Http\Resources\Json\ResourceCollection;

final class ProjectToolCollection extends ResourceCollection
{
    public $collects = ProjectToolResource::class;
}
