<?php

declare(strict_types=1);

namespace App\Actions\v1\Project;

use App\Http\Requests\v1\Project\UsageProjectRequest;
use App\Http\Resources\v1\Project\UsageCollection;
use App\Models\ApiKey;
use App\Models\Project;
use App\Services\Reporting\ReportWindow;
use App\Services\Reporting\UsageReport;
use Illuminate\Pagination\LengthAwarePaginator;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

final class UsageProjectAction
{
    use AsAction;

    public function __construct(private readonly UsageReport $report) {}

    public function handle(Project $project, Collection $data): LengthAwarePaginator
    {
        [$from, $to] = ReportWindow::resolve($data);
        $apiKeyId = $data->get('api_key_id');

        if ($apiKeyId !== null && ! ApiKey::query()->whereKey($apiKeyId)->where('project_id', $project->getKey())->exists()) {
            throw new NotFoundHttpException;
        }

        return $this->report->project(
            $project,
            $from,
            $to,
            is_string($apiKeyId) ? $apiKeyId : null,
            ReportWindow::page($data),
            ReportWindow::perPage($data),
        );
    }

    public function asController(UsageProjectRequest $request, Project $project): UsageCollection
    {
        return new UsageCollection($this->handle($project, collect($request->validated())));
    }
}
