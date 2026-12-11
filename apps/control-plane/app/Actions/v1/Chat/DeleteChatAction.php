<?php

declare(strict_types=1);

namespace App\Actions\v1\Chat;

use App\Http\Requests\v1\Chat\DeleteChatRequest;
use App\Http\Resources\v1\Cleanup\CleanupResource;
use App\Jobs\ProcessContentCleanup;
use App\Models\Chat;
use App\Models\Workspace;
use App\Services\Audit\AuditLogger;
use App\Services\Cleanup\ContentCleanupService;
use App\Services\Cleanup\ContentCutService;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;

final class DeleteChatAction
{
    use AsAction;

    public function __construct(
        private readonly ContentCutService $cut,
        private readonly ContentCleanupService $cleanup,
        private readonly AuditLogger $audit,
    ) {}

    public function handle(Chat $chat, ProjectContext $context): array
    {
        return DB::transaction(function () use ($chat, $context): array {
            $intents = $this->cut->deleteChat((string) $chat->project_id, (string) $chat->workspace_id, (string) $chat->getKey());

            $this->audit->record(
                AuditLogger::ACTION_CHAT_DELETED,
                AuditLogger::RESULT_SUCCESS,
                $context->isProjectKey() ? AuditLogger::ACTOR_API_KEY : AuditLogger::ACTOR_USER,
                $context->isProjectKey() ? $context->requireApiKeyId() : $context->actorUserId(),
                'chat',
                (string) $chat->getKey(),
                null,
                (string) $chat->project_id,
            );

            DB::afterCommit(static fn () => ProcessContentCleanup::dispatch());

            return $intents;
        });
    }

    public function asController(DeleteChatRequest $request, Workspace $workspace, Chat $chat, ProjectContext $context): CleanupResource
    {
        $intents = $this->handle($chat, $context);

        return new CleanupResource([
            'resource_type' => 'chat',
            'resource_id' => $chat->getKey(),
            'cleanup' => $this->cleanup->describe($intents),
        ]);
    }
}
