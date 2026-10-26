<?php

declare(strict_types=1);

namespace App\Actions\v1\Company;

use App\Http\Requests\v1\Company\UsageCompanyRequest;
use App\Http\Resources\v1\Company\UsageCollection;
use App\Models\ApiKey;
use App\Models\Company;
use App\Models\Project;
use App\Services\Reporting\ReportWindow;
use App\Services\Reporting\UsageReport;
use Illuminate\Pagination\LengthAwarePaginator;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

final class UsageCompanyAction
{
    use AsAction;

    public function __construct(private readonly UsageReport $report) {}

    public function handle(Company $company, Collection $data): LengthAwarePaginator
    {
        [$from, $to] = ReportWindow::resolve($data);
        $projectId = $data->get('project_id');
        $apiKeyId = $data->get('api_key_id');

        if (is_string($projectId) && ! Project::withTrashed()->whereKey($projectId)->where('company_id', $company->getKey())->exists()) {
            throw new NotFoundHttpException;
        }

        if (is_string($apiKeyId) && ! ApiKey::query()
            ->whereKey($apiKeyId)
            ->whereIn('project_id', Project::withTrashed()->where('company_id', $company->getKey())->select('id'))
            ->exists()) {
            throw new NotFoundHttpException;
        }

        return $this->report->company(
            $company,
            $from,
            $to,
            is_string($projectId) ? $projectId : null,
            is_string($apiKeyId) ? $apiKeyId : null,
            ReportWindow::page($data),
            ReportWindow::perPage($data),
        );
    }

    public function asController(UsageCompanyRequest $request, Company $company): UsageCollection
    {
        return new UsageCollection($this->handle($company, collect($request->validated())));
    }
}
