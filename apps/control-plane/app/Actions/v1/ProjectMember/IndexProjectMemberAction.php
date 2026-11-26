<?php

declare(strict_types=1);

namespace App\Actions\v1\ProjectMember;

use App\Http\Requests\v1\ProjectMember\IndexProjectMemberRequest;
use App\Http\Resources\v1\ProjectMember\ProjectMemberCollection;
use App\Models\ProjectMembership;
use App\Models\User;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Pagination\LengthAwarePaginator;
use Lorisleiva\Actions\Concerns\AsAction;

final class IndexProjectMemberAction
{
    use AsAction;

    public function __construct(
        private readonly TenancyAccess $access,
    ) {}

    public function handle(User $user, string $projectId, int $perPage): LengthAwarePaginator
    {
        $project = $this->access->managedProject($user, $projectId);

        return ProjectMembership::query()
            ->where('project_id', $project->getKey())
            ->with('user')
            ->orderBy('created_at')
            ->orderBy('id')
            ->paginate($perPage);
    }

    public function asController(IndexProjectMemberRequest $request, string $project): ProjectMemberCollection
    {
        $user = $request->user();
        assert($user instanceof User);

        return new ProjectMemberCollection(
            $this->handle($user, $project, (int) ($request->validated()['per_page'] ?? 25)),
        );
    }
}
