<?php

declare(strict_types=1);

namespace App\Actions\v1\Chat;

use App\Http\Requests\v1\Chat\StoreChatRequest;
use App\Http\Resources\v1\Chat\ChatResource;
use App\Models\Chat;
use App\Models\User;
use App\Models\Workspace;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class StoreChatAction
{
    use AsAction;

    public function handle(Collection $data, Workspace $workspace, User $user): Chat
    {
        $chat = new Chat($data->only(['team_id'])->all());
        $chat->owner()->associate($user);
        $workspace->chats()->save($chat);

        return $chat;
    }

    public function asController(StoreChatRequest $request, Workspace $workspace): JsonResponse
    {
        $chat = $this->handle(collect($request->validated()), $workspace, $request->user());

        return (new ChatResource($chat))
            ->response()
            ->setStatusCode(201);
    }
}
