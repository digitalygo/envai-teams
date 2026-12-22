<?php

declare(strict_types=1);

namespace App\Actions\v1\Project;

use App\Http\Requests\v1\Project\LogsProjectRequest;
use App\Http\Resources\v1\Project\ActivityAnalyticsResource;
use App\Http\Resources\v1\Project\LogFiltersResource;
use App\Http\Resources\v1\Project\LogsCollection;
use App\Models\ApiKey;
use App\Models\Chat;
use App\Models\Project;
use App\Models\Workspace;
use App\Services\Reporting\ProjectActivityReport;
use App\Services\Reporting\ProjectEventTypes;
use App\Services\Reporting\ProjectLogs;
use App\Services\Reporting\ReportWindow;
use Carbon\CarbonImmutable;
use Illuminate\Pagination\LengthAwarePaginator;
use Illuminate\Support\Collection;
use Illuminate\Validation\ValidationException;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

final class LogsProjectAction
{
    use AsAction;

    private const MAX_ANALYTICS_WINDOW_DAYS = 365;

    public function __construct(
        private readonly ProjectLogs $logs,
        private readonly ProjectActivityReport $activity,
        private readonly ProjectEventTypes $eventTypes,
    ) {}

    public function handle(Project $project, Collection $data): LengthAwarePaginator|array
    {
        [$from, $to] = ReportWindow::resolve($data);
        $view = $data->get('view', 'events');
        $apiKeyId = $this->optionalString($data->get('api_key_id'));
        $chatId = $this->optionalString($data->get('chat_id'));

        if ($view === 'analytics') {
            $this->assertKeysExist($project, $apiKeyId === null ? [] : [$apiKeyId]);
            $this->assertChatExists($project, $chatId);
            $this->assertHardWindow($from, $to);

            return $this->activity->aggregate($project, $from, $to, $chatId, $apiKeyId);
        }

        if ($view === 'filters') {
            $this->assertHardWindow($from, $to);

            return $this->eventTypes->list($project, $from, $to);
        }

        $apiKeyIds = $this->stringList($data->get('api_key_ids'));
        $workspaceIds = $this->stringList($data->get('workspace_ids'));
        $types = $this->stringList($data->get('types'));
        $type = $this->optionalString($data->get('type'));

        if ($apiKeyIds === [] && $apiKeyId !== null) {
            $apiKeyIds = [$apiKeyId];
        }

        if ($types === [] && $type !== null) {
            $types = [$type];
        }

        $this->assertKeysExist($project, $apiKeyIds);
        $this->assertWorkspacesExist($project, $workspaceIds);
        $this->assertChatExists($project, $chatId);

        return $this->logs->paginate(
            $project,
            $from,
            $to,
            $chatId,
            $apiKeyIds,
            $workspaceIds,
            $types,
            ReportWindow::page($data),
            ReportWindow::perPage($data, (int) config('envai.reporting.max_log_per_page', 200)),
        );
    }

    public function asController(LogsProjectRequest $request, Project $project): LogsCollection|ActivityAnalyticsResource|LogFiltersResource
    {
        $data = collect($request->validated());
        $result = $this->handle($project, $data);

        if (! is_array($result)) {
            return new LogsCollection($result);
        }

        return $data->get('view') === 'filters'
            ? new LogFiltersResource($result)
            : new ActivityAnalyticsResource($result);
    }

    private function assertHardWindow(CarbonImmutable $from, CarbonImmutable $to): void
    {
        if ($from->diffInDays($to) + 1 > self::MAX_ANALYTICS_WINDOW_DAYS) {
            throw ValidationException::withMessages(['from' => ['The requested range exceeds the maximum window.']]);
        }
    }

    private function assertKeysExist(Project $project, array $ids): void
    {
        $ids = array_values(array_unique($ids));

        if ($ids !== [] && ApiKey::query()->where('project_id', $project->getKey())->whereIn('id', $ids)->count() !== count($ids)) {
            throw new NotFoundHttpException;
        }
    }

    private function assertWorkspacesExist(Project $project, array $ids): void
    {
        $ids = array_values(array_unique($ids));

        if ($ids !== [] && Workspace::query()->where('project_id', $project->getKey())->whereIn('id', $ids)->count() !== count($ids)) {
            throw new NotFoundHttpException;
        }
    }

    private function assertChatExists(Project $project, ?string $chatId): void
    {
        if ($chatId !== null && ! Chat::query()->whereKey($chatId)->where('project_id', $project->getKey())->exists()) {
            throw new NotFoundHttpException;
        }
    }

    private function optionalString(mixed $value): ?string
    {
        return is_string($value) ? $value : null;
    }

    private function stringList(mixed $value): array
    {
        return is_array($value) ? array_values($value) : [];
    }
}
