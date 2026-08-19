<?php

declare(strict_types=1);

namespace App\Actions\v1\Completion;

use App\Http\Requests\v1\Completion\GetCompletionRequest;
use App\Http\Resources\v1\Completion\CompletionResource;
use App\Models\Chat;
use App\Models\Completion;
use App\Models\Workspace;
use Lorisleiva\Actions\Concerns\AsAction;

final class GetCompletionAction
{
    use AsAction;

    public function handle(Completion $completion): Completion
    {
        return $completion;
    }

    public function asController(GetCompletionRequest $request, Workspace $workspace, Chat $chat, Completion $completion): CompletionResource
    {
        return new CompletionResource($this->handle($completion));
    }
}
