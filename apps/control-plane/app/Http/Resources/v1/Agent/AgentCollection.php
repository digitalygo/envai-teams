<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Agent;

use Illuminate\Http\Resources\Json\ResourceCollection;

final class AgentCollection extends ResourceCollection
{
    public $collects = AgentResource::class;
}
