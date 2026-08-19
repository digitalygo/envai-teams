<?php

declare(strict_types=1);

namespace App\Actions\v1\Completion;

use App\Http\Requests\v1\Completion\IndexCompletionRequest;
use App\Http\Resources\v1\Completion\CompletionCollection;
use App\Models\Chat;
use App\Models\Completion;
use App\Models\User;
use App\Models\Workspace;
use Illuminate\Pagination\LengthAwarePaginator;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class IndexCompletionAction
{
    use AsAction;

    public function handle(User $user, Workspace $workspace, Chat $chat, Collection $data): LengthAwarePaginator
    {
        $query = Completion::query()
            ->where('workspace_id', $workspace->getKey())
            ->where('chat_id', $chat->getKey())
            ->where('user_id', $user->getKey())
            ->orderByDesc('started_at')
            ->orderBy('id');

        if ($data->has('status')) {
            $query->where('status', $data->get('status'));
        }

        if ($data->has('model_orchestrator')) {
            $query->where('model_orchestrator', $data->get('model_orchestrator'));
        }

        if ($data->has('started_at')) {
            $startedAt = $data->get('started_at');

            if (isset($startedAt['from'])) {
                $query->where('started_at', '>=', $startedAt['from']);
            }

            if (isset($startedAt['to'])) {
                $query->where('started_at', '<=', $startedAt['to']);
            }
        }

        return $query->paginate((int) ($data->get('per_page') ?? 15));
    }

    public function asController(IndexCompletionRequest $request, Workspace $workspace, Chat $chat): CompletionCollection
    {
        $completions = $this->handle($request->user(), $workspace, $chat, collect($request->validated()));

        return new CompletionCollection($completions);
    }
}
