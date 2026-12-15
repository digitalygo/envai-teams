<?php

declare(strict_types=1);

namespace App\Actions\v1\Image;

use App\Http\Requests\v1\Image\IndexGenerationsImageRequest;
use App\Http\Resources\v1\Image\ImageSummaryResource;
use App\Models\ImageGenerationSummary;
use App\Models\User;
use App\Services\Media\ImageSummaryCostResolver;
use App\Services\Media\ImageSummaryCursorCodec;
use App\Services\Tenancy\ProjectContext;
use App\Services\Tenancy\TenancyAccess;
use App\Services\Tenancy\TenantMutationGuard;
use Illuminate\Auth\AuthenticationException;
use Illuminate\Database\Eloquent\ModelNotFoundException;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

final class IndexGenerationsImageAction
{
    use AsAction;

    private const int DEFAULT_PER_PAGE = 20;

    private const array IN_PROGRESS_STATUSES = [
        'accepted',
        'submitted',
        'queued',
        'processing',
    ];

    public function __construct(
        private readonly ProjectContext $projectContext,
        private readonly ImageSummaryCostResolver $costResolver,
        private readonly TenantMutationGuard $tenantGuard,
        private readonly TenancyAccess $access,
    ) {}

    public function handle(Collection $filters, string $projectId): array
    {
        $perPage = (int) ($filters->get('per_page') ?? self::DEFAULT_PER_PAGE);

        $query = ImageGenerationSummary::query()
            ->where('project_id', $projectId)
            ->orderByDesc('created_at')
            ->orderByDesc('id');

        $status = $filters->get('status');
        if (is_string($status) && $status !== '') {
            if ($status === 'in_progress') {
                $query->whereIn('status', self::IN_PROGRESS_STATUSES)
                    ->whereRaw('expires_at > clock_timestamp()');
            } elseif ($status === 'expired_without_result') {
                $query->whereIn('status', self::IN_PROGRESS_STATUSES)
                    ->whereRaw('expires_at <= clock_timestamp()');
            } else {
                $query->where('status', $status);
            }
        }

        $model = $filters->get('model');
        if (is_string($model) && $model !== '') {
            $query->where('model', $model);
        }

        $createdAfter = $filters->get('created_after');
        if (is_string($createdAfter) && $createdAfter !== '') {
            $parsedAfter = ImageSummaryCursorCodec::parseRfc3339($createdAfter);
            assert($parsedAfter !== null);
            $query->where('created_at', '>=', $parsedAfter);
        }

        $createdBefore = $filters->get('created_before');
        if (is_string($createdBefore) && $createdBefore !== '') {
            $parsedBefore = ImageSummaryCursorCodec::parseRfc3339($createdBefore);
            assert($parsedBefore !== null);
            $query->where('created_at', '<', $parsedBefore);
        }

        $cursor = $filters->get('cursor');
        if (is_string($cursor) && $cursor !== '') {
            $decoded = ImageSummaryCursorCodec::decode($cursor);
            assert(is_array($decoded));
            [$cursorTime, $cursorId] = $decoded;
            $query->where(function ($q) use ($cursorTime, $cursorId): void {
                $q->where('created_at', '<', $cursorTime)
                    ->orWhere(function ($tie) use ($cursorTime, $cursorId): void {
                        $tie->where('created_at', '=', $cursorTime)
                            ->where('id', '<', $cursorId);
                    });
            });
        }

        $rows = $query->limit($perPage + 1)->get();
        $hasMore = $rows->count() > $perPage;
        $items = $hasMore ? $rows->slice(0, $perPage)->values() : $rows->values();

        $nextCursor = null;
        if ($hasMore && $items->isNotEmpty()) {
            $last = $items->last();
            assert($last instanceof ImageGenerationSummary);
            $nextCursor = ImageSummaryCursorCodec::encode($last->created_at, (string) $last->getKey());
        }

        $ids = $items->map(fn (ImageGenerationSummary $summary): string => (string) $summary->getKey())->all();
        $costs = $this->costResolver->resolveForProject($projectId, $ids);

        return [
            'items' => $items,
            'costs' => $costs,
            'next_cursor' => $nextCursor,
        ];
    }

    public function asController(IndexGenerationsImageRequest $request): JsonResponse
    {
        $user = $request->user();
        if (! $user instanceof User) {
            throw new AuthenticationException;
        }

        $projectId = $this->projectContext->projectId();
        $filters = collect($request->validated());

        $payload = DB::transaction(function () use ($request, $user, $projectId, $filters): array {
            try {
                $this->tenantGuard->lockProject($projectId);
            } catch (ModelNotFoundException) {
                throw new NotFoundHttpException;
            }

            $this->access->visibleProject($user, $projectId);

            $result = $this->handle($filters, $projectId);

            $data = $result['items']->map(function (ImageGenerationSummary $summary) use ($request, $result): array {
                $cost = $result['costs'][(string) $summary->getKey()] ?? null;

                return (new ImageSummaryResource($summary, $cost))->toArray($request);
            })->all();

            return [
                'data' => $data,
                'meta' => [
                    'next_cursor' => $result['next_cursor'],
                ],
            ];
        });

        return response()
            ->json($payload)
            ->header('Cache-Control', 'private, no-store');
    }
}
