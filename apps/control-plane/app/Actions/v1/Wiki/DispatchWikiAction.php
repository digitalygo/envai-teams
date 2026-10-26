<?php

declare(strict_types=1);

namespace App\Actions\v1\Wiki;

use App\Http\Requests\v1\Wiki\DispatchWikiRequest;
use App\Services\Wiki\WikiActor;
use App\Services\Wiki\WikiDispatch;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class DispatchWikiAction
{
    use AsAction;

    public function handle(Collection $data): array
    {
        return app(WikiDispatch::class)->execute(new WikiActor($data['project_id'], $data['api_key_id'], null, $data['workspace_id'], $data['actor']), $data['action'], $data['arguments'] ?? []);
    }

    public function asController(DispatchWikiRequest $request): JsonResponse
    {
        return response()->json(['data' => $this->handle(collect($request->validated()))]);
    }
}
