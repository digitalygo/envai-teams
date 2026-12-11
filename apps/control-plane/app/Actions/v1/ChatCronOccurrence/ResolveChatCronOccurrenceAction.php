<?php

declare(strict_types=1);

namespace App\Actions\v1\ChatCronOccurrence;

use App\Exceptions\CronApiException;
use App\Http\Requests\v1\ChatCronOccurrence\ResolveChatCronOccurrenceRequest;
use App\Http\Resources\v1\ChatCron\ChatCronOccurrenceResource;
use App\Models\ChatCronOccurrence;
use App\Services\ChatCron\ChatCronOccurrenceResolver;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class ResolveChatCronOccurrenceAction
{
    use AsAction;

    public function handle(Collection $data, string $occurrenceId, ChatCronOccurrenceResolver $resolver): ChatCronOccurrence
    {
        $occurrence = ChatCronOccurrence::query()->whereKey($occurrenceId)->first();

        if ($occurrence === null) {
            throw CronApiException::notFound('occurrence_not_found');
        }

        return $resolver->resolve($occurrence, (string) $data->get('lease_token'));
    }

    public function asController(
        ResolveChatCronOccurrenceRequest $request,
        string $occurrence,
        ChatCronOccurrenceResolver $resolver,
    ): JsonResponse {
        $resolved = $this->handle(collect($request->validated()), $occurrence, $resolver);

        return response()->json([
            'data' => (new ChatCronOccurrenceResource($resolved))->resolve(),
        ], 200, [], JSON_UNESCAPED_UNICODE);
    }
}
