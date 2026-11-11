<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\User;

use App\Http\Resources\v1\Auth\UserResource;
use Illuminate\Http\Resources\Json\ResourceCollection;

final class UserCollection extends ResourceCollection
{
    public $collects = UserResource::class;
}
