<?php

declare(strict_types=1);

namespace App\Actions\v1\Project;

use App\Http\Requests\v1\Project\LogsProjectRequest;
use App\Http\Resources\v1\Project\ActivityAnalyticsResource;
use App\Http\Resources\v1\Project\LogsCollection;
use App\Models\ApiKey;
use App\Models\Chat;
use App\Models\Project;
use App\Services\Reporting\ProjectActivityReport;
use App\Services\Reporting\ProjectLogs;
use App\Services\Reporting\ReportWindow;
use Illuminate\Pagination\LengthAwarePaginator;
use Illuminate\Support\Collection;
use Illuminate\Validation\ValidationException;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

final class LogsProjectAction
{
    use AsAction;

    public function __construct(
        private readonly ProjectLogs $logs,
        private readonly ProjectActivityReport $activity,
    ) {}

    public function handle(Project $project, Collection $data): LengthAwarePaginator|array
    {
        [$from, $to] = ReportWindow::resolve($data);
        $apiKeyId = $data->get('api_key_id');
        $chatId = $data->get('chat_id');

        if (is_string($apiKeyId) && ! ApiKey::query()->whereKey($apiKeyId)->where('project_id', $project->getKey())->exists()) {
            throw new NotFoundHttpException;
        }

        if (is_string($chatId) && ! Chat::query()->whereKey($chatId)->where('project_id', $project->getKey())->exists()) {
            throw new NotFoundHttpException;
        }

        if ($data->get('view') === 'analytics') {
            if ($from->diffInDays($to) + 1 > 90) {
                throw ValidationException::withMessages(['from' => ['The requested range exceeds the maximum window.']]);
            }

            return $this->activity->aggregate(
                $project,
                $from,
                $to,
                is_string($chatId) ? $chatId : null,
                is_string($apiKeyId) ? $apiKeyId : null,
            );
        }

        return $this->logs->paginate(
            $project,
            $from,
            $to,
            is_string($chatId) ? $chatId : null,
            is_string($apiKeyId) ? $apiKeyId : null,
            is_string($data->get('type')) ? (string) $data->get('type') : null,
            ReportWindow::page($data),
            ReportWindow::perPage($data, (int) config('envai.reporting.max_log_per_page', 100)),
        );
    }

    public function asController(LogsProjectRequest $request, Project $project): LogsCollection|ActivityAnalyticsResource
    {
        $result = $this->handle($project, collect($request->validated()));

        return is_array($result) ? new ActivityAnalyticsResource($result) : new LogsCollection($result);
    }
}
