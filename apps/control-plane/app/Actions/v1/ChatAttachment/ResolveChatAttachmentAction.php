<?php

declare(strict_types=1);

namespace App\Actions\v1\ChatAttachment;

use App\Http\Requests\v1\ChatAttachment\ResolveChatAttachmentRequest;
use App\Services\ChatAttachments\AcceptedInputStore;
use App\Services\ChatAttachments\MessagePreparation;
use App\Services\ChatAttachments\ProtectedOcrWork;
use App\Services\Wiki\WikiException;
use Illuminate\Database\QueryException;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class ResolveChatAttachmentAction
{
    use AsAction;

    private const PROTECTED_OCR_PURPOSE = 'ocr_text';

    private const PROTECTED_OCR_STATUSES = ['pending', 'ready', 'failed'];

    public function handle(Collection $data): array
    {
        if ($data->has('content')) {
            $content = $data->get('content');
            $scope = $data->only(['project_id', 'api_key_id', 'workspace_id', 'chat_id'])->all();
            if (($content['purpose'] ?? null) === self::PROTECTED_OCR_PURPOSE) {
                return $this->pollProtectedOcr($scope, $content);
            }

            return app(AcceptedInputStore::class)->read($scope, $content);
        }

        return app(MessagePreparation::class)->prepare($data->all());
    }

    public function asController(ResolveChatAttachmentRequest $request): JsonResponse
    {
        $data = collect($request->validated());
        if ($request->routeIs('internal.chat-attachments.replay')) {
            $data->put('replay_only', true);
        }

        return response()->json(['data' => $this->handle($data)], 200, ['Cache-Control' => 'no-store']);
    }

    private function pollProtectedOcr(array $scope, #[\SensitiveParameter] array $content): array
    {
        if (! config('chat_attachments.protected_ocr_enabled')) {
            throw new WikiException('chat_attachments_unavailable', 426);
        }
        $proof = [
            ...$scope,
            'input_id' => $content['input_id'],
            'attachment_id' => $content['attachment_id'],
            'revision' => (int) $content['revision'],
            'original_sha256' => $content['sha256'],
            'original_bytes' => (int) $content['bytes'],
            'turn_id' => $content['turn_id'],
            'claim_token' => $content['claim_token'],
            'fence' => (int) $content['fence'],
        ];
        $binding = [
            'input_id' => $proof['input_id'],
            'attachment_id' => $proof['attachment_id'],
            'revision' => $proof['revision'],
            'sha256' => $proof['original_sha256'],
            'bytes' => $proof['original_bytes'],
            'turn_id' => $proof['turn_id'],
        ];

        $work = app(ProtectedOcrWork::class);
        try {
            $poll = $work->poll($proof);
        } catch (QueryException) {
            throw new WikiException('attachment_input_preparation_pending', 503);
        }

        return $this->workerResult($poll, $binding);
    }

    private function workerResult(#[\SensitiveParameter] array $poll, array $binding): array
    {
        $status = $poll['status'] ?? null;
        if (! in_array($status, self::PROTECTED_OCR_STATUSES, true)) {
            throw new WikiException('attachment_input_preparation_pending', 503);
        }
        foreach ($binding as $field => $expected) {
            $actual = $poll[$field] ?? null;
            if ($actual !== $expected && (! is_int($expected) || $actual !== (string) $expected)) {
                throw new WikiException('attachment_input_preparation_pending', 503);
            }
        }
        $result = ['status' => $status, ...$binding];
        if ($status === 'ready') {
            if (! is_string($poll['text'] ?? null)) {
                throw new WikiException('attachment_input_preparation_pending', 503);
            }
            $result['text'] = $poll['text'];
        }

        return $result;
    }
}
