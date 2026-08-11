<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Chat;

use Illuminate\Http\Resources\Json\ResourceCollection;

final class ChatCollection extends ResourceCollection
{
    public $collects = ChatResource::class;
}
