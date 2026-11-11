<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\ChatCron;

use Illuminate\Http\Resources\Json\ResourceCollection;

final class ChatCronCollection extends ResourceCollection
{
    public $collects = ChatCronResource::class;
}
