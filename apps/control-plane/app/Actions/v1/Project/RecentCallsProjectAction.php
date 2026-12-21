<?php

declare(strict_types=1);

namespace App\Actions\v1\Project;

use App\Models\Project;
use App\Services\Reporting\RecentProjectCalls;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Facades\Gate;
use Lorisleiva\Actions\Concerns\AsAction;

final class RecentCallsProjectAction
{
    use AsAction;

    public function __construct(private readonly RecentProjectCalls $calls) {}

    public function asController(Project $project): JsonResponse
    {
        Gate::authorize('view', $project);

        return response()->json(['data' => $this->calls->list($project)]);
    }
}
