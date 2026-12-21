<?php

declare(strict_types=1);

namespace App\Actions\v1\Project;

use App\Http\Requests\v1\Project\ProjectCallsRequest;
use App\Models\ApiKey;
use App\Models\Project;
use App\Services\Reporting\ProjectCallReport;
use App\Services\Reporting\ReportWindow;
use Illuminate\Http\JsonResponse;
use Illuminate\Validation\ValidationException;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

final class ProjectCallsAction
{
    use AsAction;

    public function __construct(private readonly ProjectCallReport $calls) {}

    public function asController(ProjectCallsRequest $request, Project $project): JsonResponse
    {
        $data = $request->validated();
        [$from, $to] = ReportWindow::resolve(collect($data));
        if (($data['view'] ?? null) === 'filters') {
            return response()->json(['data' => $this->calls->filters($project, $from, $to)]);
        }

        $ids = $data['api_key_ids'] ?? [];
        if ($ids !== [] && ApiKey::query()->where('project_id', $project->getKey())->whereIn('id', $ids)->count() !== count($ids)) {
            throw new NotFoundHttpException;
        }

        if (($data['view'] ?? null) === 'analytics') {
            return response()->json($this->calls->analytics($project, $from, $to, $data));
        }

        $before = isset($data['cursor']) ? $this->calls->decodeCursor($data['cursor'], $from, $to) : null;
        if (isset($data['cursor']) && $before === null) {
            throw ValidationException::withMessages(['cursor' => ['Invalid call history cursor.']]);
        }

        return response()->json($this->calls->history($project, $from, $to, $data, $before));
    }
}
