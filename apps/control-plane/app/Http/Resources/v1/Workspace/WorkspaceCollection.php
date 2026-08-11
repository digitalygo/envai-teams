<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Workspace;

use Illuminate\Http\Resources\Json\ResourceCollection;

final class WorkspaceCollection extends ResourceCollection
{
    public $collects = WorkspaceResource::class;
}
