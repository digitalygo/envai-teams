<?php

declare(strict_types=1);

namespace App\Actions\v1\ChatAttachment;

use App\Http\Requests\v1\ChatAttachment\ResolveChatAttachmentRequest;
use App\Services\ChatAttachments\MessagePreparation;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class ResolveChatAttachmentAction
{
    use AsAction;

    public function handle(Collection $data): array
    {
        return app(MessagePreparation::class)->prepare($data->all());
    }

    public function asController(ResolveChatAttachmentRequest $request): JsonResponse
    {
        return response()->json(['data' => $this->handle(collect($request->validated()))]);
    }
}
