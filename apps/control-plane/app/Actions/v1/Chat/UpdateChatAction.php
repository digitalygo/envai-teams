<?php

declare(strict_types=1);

namespace App\Actions\v1\Chat;

use App\Http\Requests\v1\Chat\UpdateChatRequest;
use App\Http\Resources\v1\Chat\ChatResource;
use App\Models\Chat;
use App\Models\Workspace;
use App\Services\Audit\AuditLogger;
use App\Services\Tenancy\ProjectContext;
use App\Services\Tenancy\TenantMutationGuard;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;

final class UpdateChatAction
{
    use AsAction;

    public function __construct(
        private readonly TenantMutationGuard $guard,
        private readonly AuditLogger $audit,
    ) {}

    public function handle(Collection $data, Chat $chat, ProjectContext $context): Chat
    {
        return DB::transaction(function () use ($data, $chat, $context): Chat {
            $this->guard->lockProject((string) $chat->project_id);

            $current = Chat::query()
                ->whereKey($chat->getKey())
                ->where('project_id', $chat->project_id)
                ->where('workspace_id', $chat->workspace_id)
                ->lockForUpdate()
                ->firstOrFail();

            $updates = $data->only(['title', 'compaction_threshold']);

            if ($updates->isNotEmpty()) {
                $current->forceFill($updates->all())->save();
            }

            $this->audit->record(
                AuditLogger::ACTION_CHAT_UPDATED,
                AuditLogger::RESULT_SUCCESS,
                $context->isProjectKey() ? AuditLogger::ACTOR_API_KEY : AuditLogger::ACTOR_USER,
                $context->isProjectKey() ? $context->requireApiKeyId() : $context->actorUserId(),
                'chat',
                (string) $current->getKey(),
                null,
                (string) $current->project_id,
            );

            return $current;
        });
    }

    public function asController(UpdateChatRequest $request, Workspace $workspace, Chat $chat, ProjectContext $context): ChatResource
    {
        return new ChatResource($this->handle(collect($request->validated()), $chat, $context));
    }
}
