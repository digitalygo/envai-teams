<?php

declare(strict_types=1);

namespace App\Actions\v1\Team;

use App\Http\Requests\v1\Team\IndexTeamRequest;
use App\Http\Resources\v1\Team\TeamCollection;
use App\Models\Team;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Database\Eloquent\Collection as EloquentCollection;
use Lorisleiva\Actions\Concerns\AsAction;

final class IndexTeamAction
{
    use AsAction;

    public function handle(ProjectContext $context): EloquentCollection
    {
        return Team::query()
            ->where('project_id', $context->projectId())
            ->with('members')
            ->orderBy('created_at')
            ->orderBy('id')
            ->get();
    }

    public function asController(IndexTeamRequest $request, ProjectContext $context): TeamCollection
    {
        return new TeamCollection($this->handle($context));
    }
}
