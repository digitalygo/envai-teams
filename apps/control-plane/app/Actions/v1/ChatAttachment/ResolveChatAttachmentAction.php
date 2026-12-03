<?php

declare(strict_types=1);

namespace App\Actions\v1\ChatAttachment;

use App\Http\Requests\v1\ChatAttachment\ResolveChatAttachmentRequest;
use App\Services\ChatAttachments\AcceptedInputStore;
use App\Services\ChatAttachments\MessagePreparation;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class ResolveChatAttachmentAction
{
    use AsAction;

    public function handle(Collection $data): array
    {
        if ($data->has('content')) {
            return app(AcceptedInputStore::class)->read($data->only(['project_id', 'api_key_id', 'workspace_id', 'chat_id'])->all(), $data['content']);
        }

        return app(MessagePreparation::class)->prepare($data->all());
    }

    public function asController(ResolveChatAttachmentRequest $request): JsonResponse
    {
        return response()->json(['data' => $this->handle(collect($request->validated()))], 200, ['Cache-Control' => 'no-store']);
    }
}
