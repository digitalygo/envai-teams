<?php

declare(strict_types=1);

namespace App\Actions\v1\Chat;

use App\Http\Requests\v1\Chat\IndexChatRequest;
use App\Http\Resources\v1\Chat\ChatCollection;
use App\Models\Chat;
use App\Models\Workspace;
use Illuminate\Database\Eloquent\Collection as EloquentCollection;
use Lorisleiva\Actions\Concerns\AsAction;

final class IndexChatAction
{
    use AsAction;

    public function handle(Workspace $workspace): EloquentCollection
    {
        return Chat::query()
            ->where('workspace_id', $workspace->getKey())
            ->where('project_id', $workspace->project_id)
            ->orderBy('created_at')
            ->orderBy('id')
            ->get();
    }

    public function asController(IndexChatRequest $request, Workspace $workspace): ChatCollection
    {
        return new ChatCollection($this->handle($workspace));
    }
}
