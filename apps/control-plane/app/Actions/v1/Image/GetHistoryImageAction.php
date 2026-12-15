<?php

declare(strict_types=1);

namespace App\Actions\v1\Image;

use App\Http\Requests\v1\Image\GetHistoryImageRequest;
use App\Http\Resources\v1\Image\ImageSummaryResource;
use App\Models\ImageGenerationSummary;
use App\Models\User;
use App\Services\Media\ImageSummaryCostResolver;
use App\Services\Tenancy\ProjectContext;
use App\Services\Tenancy\TenancyAccess;
use App\Services\Tenancy\TenantMutationGuard;
use Illuminate\Auth\AuthenticationException;
use Illuminate\Database\Eloquent\ModelNotFoundException;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

final class GetHistoryImageAction
{
    use AsAction;

    public function __construct(
        private readonly ProjectContext $projectContext,
        private readonly ImageSummaryCostResolver $costResolver,
        private readonly TenantMutationGuard $tenantGuard,
        private readonly TenancyAccess $access,
    ) {}

    public function handle(string $recordId, string $projectId): array
    {
        $summary = ImageGenerationSummary::query()
            ->where('project_id', $projectId)
            ->whereKey($recordId)
            ->first();

        if ($summary === null) {
            abort(404);
        }

        $costs = $this->costResolver->resolveForProject($projectId, [(string) $summary->getKey()]);

        return [
            'summary' => $summary,
            'cost' => $costs[(string) $summary->getKey()] ?? null,
        ];
    }

    public function asController(GetHistoryImageRequest $request): JsonResponse
    {
        $user = $request->user();
        if (! $user instanceof User) {
            throw new AuthenticationException;
        }

        $projectId = $this->projectContext->projectId();
        $recordId = $request->route('record');
        assert(is_string($recordId));

        $data = DB::transaction(function () use ($request, $user, $projectId, $recordId): array {
            try {
                $this->tenantGuard->lockProject($projectId);
            } catch (ModelNotFoundException) {
                throw new NotFoundHttpException;
            }

            $this->access->visibleProject($user, $projectId);

            $result = $this->handle($recordId, $projectId);

            return (new ImageSummaryResource($result['summary'], $result['cost']))->toArray($request);
        });

        return response()
            ->json([
                'data' => $data,
            ])
            ->header('Cache-Control', 'private, no-store');
    }
}
