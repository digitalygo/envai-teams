<?php

declare(strict_types=1);

namespace App\Actions\v1\ChatAttachment;

use App\Http\Requests\v1\ChatAttachment\DeleteChatAttachmentRequest;
use App\Models\Chat;
use App\Models\ChatAttachment;
use App\Models\Workspace;
use App\Services\ChatAttachments\AttachmentService;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class DeleteChatAttachmentAction
{
    use AsAction;

    public function handle(Collection $data, Chat $chat, ?ChatAttachment $source = null): array
    {
        return app(AttachmentService::class)->describe(app(AttachmentService::class)->remove($source));
    }

    public function asController(DeleteChatAttachmentRequest $request, Workspace $workspace, Chat $chat): JsonResponse
    {
        return response()->json(['data' => $this->handle(collect($request->validated()), $chat, $request->attachment())], 202);
    }
}
