<?php

declare(strict_types=1);

namespace App\Actions\v1\ChatAttachment;

use App\Http\Requests\v1\ChatAttachment\IndexChatAttachmentRequest;
use App\Models\Chat;
use App\Models\ChatAttachment;
use App\Models\Workspace;
use App\Services\ChatAttachments\AttachmentService;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class IndexChatAttachmentAction
{
    use AsAction;

    public function handle(Collection $data, Chat $chat, ?ChatAttachment $source = null): array
    {
        return ['attachments' => ChatAttachment::query()->where('project_id', $chat->project_id)->where('chat_id', $chat->id)->where('workspace_id', $chat->workspace_id)->where('lifecycle', '!=', 'deleted')->orderBy('id')->get()->map(fn (ChatAttachment $file): array => app(AttachmentService::class)->describe($file))->all()];
    }

    public function asController(IndexChatAttachmentRequest $request, Workspace $workspace, Chat $chat): JsonResponse
    {
        return response()->json(['data' => $this->handle(collect($request->validated()), $chat, null)], 200);
    }
}
