<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\UserTool;

use Illuminate\Http\Resources\Json\ResourceCollection;

final class UserToolCollection extends ResourceCollection
{
    public $collects = UserToolResource::class;
}
