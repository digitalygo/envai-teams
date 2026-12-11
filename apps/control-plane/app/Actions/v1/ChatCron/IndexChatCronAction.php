<?php

declare(strict_types=1);

namespace App\Actions\v1\ChatCron;

use App\Http\Requests\v1\ChatCron\IndexChatCronRequest;
use App\Http\Resources\v1\ChatCron\ChatCronCollection;
use App\Models\ChatCron;
use App\Models\Workspace;
use App\Services\ChatCron\Enums\ChatCronStatus;
use Illuminate\Database\Eloquent\Collection as EloquentCollection;
use Lorisleiva\Actions\Concerns\AsAction;

final class IndexChatCronAction
{
    use AsAction;

    public function handle(Workspace $workspace, array $filters): EloquentCollection
    {
        return ChatCron::query()
            ->where('project_id', $workspace->project_id)
            ->where('workspace_id', $workspace->getKey())
            ->where('status', '!=', ChatCronStatus::Cancelled->value)
            ->when(
                isset($filters['origin_chat_id']),
                fn ($query) => $query->where('origin_chat_id', $filters['origin_chat_id']),
            )
            ->when(
                isset($filters['status']),
                fn ($query) => $query->where('status', $filters['status']),
            )
            ->orderBy('created_at')
            ->orderBy('id')
            ->get();
    }

    public function asController(IndexChatCronRequest $request, Workspace $workspace): ChatCronCollection
    {
        return new ChatCronCollection($this->handle($workspace, $request->validated()));
    }
}
