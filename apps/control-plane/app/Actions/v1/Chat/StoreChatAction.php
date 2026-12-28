<?php

declare(strict_types=1);

namespace App\Actions\v1\Chat;

use App\Http\Requests\v1\Chat\StoreChatRequest;
use App\Http\Resources\v1\Chat\ChatResource;
use App\Models\Chat;
use App\Models\Team;
use App\Models\Workspace;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Illuminate\Validation\ValidationException;
use Lorisleiva\Actions\Concerns\AsAction;

final class StoreChatAction
{
    use AsAction;

    public function handle(Collection $data, Workspace $workspace, ProjectContext $context): Chat
    {
        return DB::transaction(function () use ($data, $workspace, $context): Chat {
            $teamId = (string) $data->get('team_id');

            $team = Team::query()
                ->whereKey($teamId)
                ->where('project_id', $context->projectId())
                ->whereNull('deleted_at')
                ->lockForUpdate()
                ->first();

            if ($team === null) {
                throw ValidationException::withMessages([
                    'team_id' => ['The selected team id is invalid.'],
                ]);
            }

            $chat = new Chat(['team_id' => $team->getKey()]);
            $chat->forceFill([
                'project_id' => $context->projectId(),
                'created_by_user_id' => $context->actorUserId(),
                'compaction_threshold' => $data->get('compaction_threshold'),
                'title' => $data->get('title'),
            ]);
            $workspace->chats()->save($chat);

            return $chat;
        });
    }

    public function asController(StoreChatRequest $request, Workspace $workspace, ProjectContext $context): JsonResponse
    {
        $chat = $this->handle(collect($request->validated()), $workspace, $context);

        return (new ChatResource($chat))
            ->response()
            ->setStatusCode(201);
    }
}
