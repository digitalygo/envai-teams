<?php

declare(strict_types=1);

namespace App\Actions\v1\Chat;

use App\Http\Requests\v1\Chat\GetChatRequest;
use App\Http\Resources\v1\Chat\ChatResource;
use App\Models\Chat;
use App\Models\Workspace;
use Lorisleiva\Actions\Concerns\AsAction;

final class GetChatAction
{
    use AsAction;

    public function handle(Workspace $workspace, Chat $chat): Chat
    {
        return $chat;
    }

    public function asController(GetChatRequest $request, Workspace $workspace, Chat $chat): ChatResource
    {
        return new ChatResource($this->handle($workspace, $chat));
    }
}
