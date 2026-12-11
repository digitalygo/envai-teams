<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Project;

use Illuminate\Http\Resources\Json\ResourceCollection;

final class ProjectCollection extends ResourceCollection
{
    public $collects = ProjectResource::class;
}
