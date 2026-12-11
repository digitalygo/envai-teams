<?php

declare(strict_types=1);

namespace App\Actions\v1\ChatCronOccurrence;

use App\Exceptions\CronApiException;
use App\Http\Requests\v1\ChatCronOccurrence\AdmitChatCronOccurrenceRequest;
use App\Http\Resources\v1\ChatCron\ChatCronOccurrenceResource;
use App\Models\ChatCronOccurrence;
use App\Services\ChatCron\ChatCronAdmission;
use App\Services\ChatCron\ChatCronAdmitter;
use App\Services\ChatCron\Enums\ChatCronDispatchMode;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class AdmitChatCronOccurrenceAction
{
    use AsAction;

    public function handle(
        Collection $data,
        string $occurrenceId,
        ChatCronAdmitter $admitter,
    ): ChatCronAdmission {
        $occurrence = ChatCronOccurrence::query()->whereKey($occurrenceId)->first();

        if ($occurrence === null) {
            throw CronApiException::notFound('occurrence_not_found');
        }

        return $admitter->admit(
            $occurrence,
            (string) $data->get('lease_token'),
            (string) $data->get('turn_id'),
            (string) $data->get('execution_api_key_id'),
            ChatCronDispatchMode::from((string) $data->get('dispatch_mode')),
        );
    }

    public function asController(
        AdmitChatCronOccurrenceRequest $request,
        string $occurrence,
        ChatCronAdmitter $admitter,
    ): JsonResponse {
        $data = $request->validated();

        $admission = $this->handle(collect($data), $occurrence, $admitter);

        $payload = (new ChatCronOccurrenceResource($admission->occurrence))->resolve();
        $payload['outcome'] = $admission->outcome();

        return response()->json(['data' => $payload], 200, [], JSON_UNESCAPED_UNICODE);
    }
}
