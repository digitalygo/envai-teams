<?php

declare(strict_types=1);

namespace App\Actions\v1\Project;

use App\Http\Requests\v1\Project\IndexProjectRequest;
use App\Http\Resources\v1\Project\ProjectCollection;
use App\Models\User;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Pagination\LengthAwarePaginator;
use Lorisleiva\Actions\Concerns\AsAction;

final class IndexProjectAction
{
    use AsAction;

    public function __construct(
        private readonly TenancyAccess $access,
    ) {}

    public function handle(User $user, string $companyId, int $perPage): LengthAwarePaginator
    {
        $company = $this->access->visibleCompany($user, $companyId);

        return $this->access->companyProjects($user, $company)
            ->orderBy('created_at')
            ->orderBy('id')
            ->paginate($perPage);
    }

    public function asController(IndexProjectRequest $request, string $company): ProjectCollection
    {
        $user = $request->user();
        assert($user instanceof User);

        return new ProjectCollection(
            $this->handle($user, $company, (int) ($request->validated()['per_page'] ?? 25)),
        );
    }
}
