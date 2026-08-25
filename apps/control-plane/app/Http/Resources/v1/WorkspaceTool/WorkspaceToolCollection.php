<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\WorkspaceTool;

use Illuminate\Http\Resources\Json\ResourceCollection;

final class WorkspaceToolCollection extends ResourceCollection
{
    public $collects = WorkspaceToolResource::class;
}
