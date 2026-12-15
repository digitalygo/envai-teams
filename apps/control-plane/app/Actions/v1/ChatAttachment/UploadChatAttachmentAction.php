<?php

declare(strict_types=1);

namespace App\Actions\v1\ChatAttachment;

use App\Http\Requests\v1\ChatAttachment\UploadChatAttachmentRequest;
use App\Models\Chat;
use App\Models\ChatAttachment;
use App\Models\Workspace;
use App\Services\ChatAttachments\AttachmentService;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class UploadChatAttachmentAction
{
    use AsAction;

    public function handle(Collection $data, Chat $chat, ?ChatAttachment $source = null): array
    {
        return app(AttachmentService::class)->describe(app(AttachmentService::class)->accept($chat, $data['file'], $data['idempotency_key'], app(ProjectContext::class), $data['mode'] ?? 'native'));
    }

    public function asController(UploadChatAttachmentRequest $request, Workspace $workspace, Chat $chat): JsonResponse
    {
        return response()->json(['data' => $this->handle(collect($request->validated()), $chat, null)], 202);
    }
}
