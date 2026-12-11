<?php

declare(strict_types=1);

namespace App\Actions\v1\ChatCron;

use App\Http\Requests\v1\ChatCron\GetChatCronRequest;
use App\Http\Resources\v1\ChatCron\ChatCronResource;
use App\Models\ChatCron;
use App\Models\Workspace;
use Lorisleiva\Actions\Concerns\AsAction;

final class GetChatCronAction
{
    use AsAction;

    public function handle(ChatCron $cron): ChatCron
    {
        return $cron;
    }

    public function asController(GetChatCronRequest $request, Workspace $workspace, ChatCron $cron): ChatCronResource
    {
        return new ChatCronResource($this->handle($cron));
    }
}
