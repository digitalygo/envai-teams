<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Team;

use Illuminate\Http\Resources\Json\ResourceCollection;

final class TeamCollection extends ResourceCollection
{
    public $collects = TeamResource::class;
}
