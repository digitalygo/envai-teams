<?php

declare(strict_types=1);

namespace App\Actions\v1\Project;

use App\Http\Requests\v1\Project\GetProjectRequest;
use App\Http\Resources\v1\Project\ProjectResource;
use App\Models\Project;
use App\Models\User;
use App\Services\Tenancy\TenancyAccess;
use Lorisleiva\Actions\Concerns\AsAction;

final class GetProjectAction
{
    use AsAction;

    public function __construct(
        private readonly TenancyAccess $access,
    ) {}

    public function handle(User $user, string $projectId): Project
    {
        return $this->access->visibleProject($user, $projectId);
    }

    public function asController(GetProjectRequest $request, string $project): ProjectResource
    {
        $user = $request->user();
        assert($user instanceof User);

        return new ProjectResource($this->handle($user, $project));
    }
}
