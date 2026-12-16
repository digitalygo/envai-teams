<?php

declare(strict_types=1);

namespace App\Services\Cleanup;

use App\Models\ContentCleanupIntent;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Log;
use Throwable;

final class ContentCleanupService
{
    private const PROCESSING_LEASE_SECONDS = 300;

    public function __construct(
        private readonly WorkspaceContentCleanup $workspaceCleanup,
        private readonly MediaProjectCleanup $mediaCleanup,
        private readonly ?ImageSummaryCleanup $summaryCleanup = null,
    ) {}

    public function processDue(int $limit = 25): int
    {
        $this->alertOverdueOpenIntents();

        $ids = ContentCleanupIntent::query()
            ->where(function ($query): void {
                $query->whereIn('status', [ContentCleanupIntent::STATUS_PENDING, ContentCleanupIntent::STATUS_FAILED])
                    ->orWhere(function ($stale): void {
                        $stale->where('status', ContentCleanupIntent::STATUS_PROCESSING)
                            ->where('started_at', '<=', now()->subSeconds(self::PROCESSING_LEASE_SECONDS));
                    });
            })
            ->orderBy('attempts')
            ->orderByRaw("CASE kind WHEN 'workspace' THEN 0 WHEN 'chat' THEN 0 WHEN 'project' THEN 1 ELSE 2 END")
            ->orderBy('created_at')
            ->orderBy('id')
            ->limit($limit)
            ->pluck('id');

        $completed = 0;

        foreach ($ids as $id) {
            if ($this->run($this->claim((string) $id))) {
                $completed++;
            }
        }

        return $completed;
    }

    public function process(string $intentId): bool
    {
        $lease = $this->claim($intentId);

        if ($lease === null) {
            return false;
        }

        $this->alertWhenOverdue($lease->intent);

        return $this->run($lease);
    }

    public function claim(string $intentId): ?CleanupLease
    {
        return DB::transaction(function () use ($intentId): ?CleanupLease {
            $intent = ContentCleanupIntent::query()->whereKey($intentId)->lockForUpdate()->first();

            if ($intent === null || $intent->status === ContentCleanupIntent::STATUS_COMPLETED) {
                return null;
            }

            if ($intent->status === ContentCleanupIntent::STATUS_PROCESSING
                && $intent->started_at !== null
                && $intent->started_at->greaterThan(now()->subSeconds(self::PROCESSING_LEASE_SECONDS))) {
                return null;
            }

            $intent->forceFill([
                'status' => ContentCleanupIntent::STATUS_PROCESSING,
                'attempts' => $intent->attempts + 1,
                'started_at' => now(),
                'last_error_code' => null,
            ])->save();

            return new CleanupLease($intent, $intent->attempts);
        });
    }

    public function complete(CleanupLease $lease, bool $executed): bool
    {
        if (! $executed) {
            $this->release($lease, 'cleanup_dependencies_pending');

            return false;
        }

        return DB::transaction(function () use ($lease): bool {
            $projects = $this->lockCutProjects($lease->intent);
            $intent = ContentCleanupIntent::query()->whereKey($lease->intent->getKey())->lockForUpdate()->first();

            if (! $this->owns($intent, $lease)) {
                return false;
            }

            if ($projects === null || ! $this->dependenciesCompleted($intent)
                || ! $this->requiredChildrenCompleted($intent, $projects)) {
                $this->markPending($intent, 'cleanup_dependencies_pending');

                return false;
            }

            if ($projects !== []) {
                try {
                    $this->mediaCleanup->assertClear($projects);
                } catch (CleanupException $exception) {
                    $this->markPending($intent, $exception->errorCode);

                    return false;
                }
            }

            $intent->forceFill([
                'status' => ContentCleanupIntent::STATUS_COMPLETED,
                'finished_at' => now(),
                'last_error_code' => null,
            ])->save();

            return true;
        });
    }

    public function release(CleanupLease $lease, string $errorCode): void
    {
        ContentCleanupIntent::query()
            ->whereKey($lease->intent->getKey())
            ->where('status', ContentCleanupIntent::STATUS_PROCESSING)
            ->where('attempts', $lease->attempt)
            ->update([
                'status' => ContentCleanupIntent::STATUS_PENDING,
                'last_error_code' => $errorCode,
                'updated_at' => now(),
            ]);
    }

    public function recordFailure(CleanupLease $lease, string $errorCode): void
    {
        $recorded = ContentCleanupIntent::query()
            ->whereKey($lease->intent->getKey())
            ->where('status', ContentCleanupIntent::STATUS_PROCESSING)
            ->where('attempts', $lease->attempt)
            ->update([
                'status' => ContentCleanupIntent::STATUS_PENDING,
                'last_error_code' => $errorCode,
                'updated_at' => now(),
            ]);

        if ($recorded === 0) {
            return;
        }

        Log::warning('content_cleanup_pending', [
            'intent_id' => $lease->intent->getKey(),
            'kind' => $lease->intent->kind,
            'error_code' => $errorCode,
        ]);
    }

    public function alertOverdueOpenIntents(): int
    {
        $alerted = 0;

        foreach (ContentCleanupIntent::query()->open()->where('deadline_at', '<=', now())->orderBy('id')->cursor() as $intent) {
            $this->alertWhenOverdue($intent);
            $alerted++;
        }

        return $alerted;
    }

    public function describe(array $intents): array
    {
        $ids = array_map(static fn (ContentCleanupIntent $intent): string => (string) $intent->getKey(), $intents);

        return ContentCleanupIntent::query()
            ->whereIn('id', $ids)
            ->orderBy('created_at')
            ->orderBy('id')
            ->get()
            ->map(static fn (ContentCleanupIntent $intent): array => [
                'id' => $intent->getKey(),
                'kind' => $intent->kind,
                'status' => $intent->status,
                'attempts' => $intent->attempts,
                'deadline_at' => $intent->deadline_at?->toISOString(),
                'started_at' => $intent->started_at?->toISOString(),
                'finished_at' => $intent->finished_at?->toISOString(),
                'last_error_code' => $intent->last_error_code,
            ])
            ->all();
    }

    private function run(?CleanupLease $lease): bool
    {
        if ($lease === null) {
            return false;
        }

        try {
            $executed = $this->execute($lease->intent);

            if ($executed) {
                $this->complete($lease, true);
            } else {
                $this->release($lease, 'cleanup_dependencies_pending');
            }
        } catch (CleanupException $exception) {
            $this->recordFailure($lease, $exception->errorCode);
        } catch (Throwable) {
            $this->recordFailure($lease, 'cleanup_internal_error');
        }

        return $lease->intent->fresh()?->status === ContentCleanupIntent::STATUS_COMPLETED;
    }

    private function execute(ContentCleanupIntent $intent): bool
    {
        if ($intent->kind === ContentCleanupIntent::KIND_WORKSPACE) {
            $this->workspaceCleanup->cleanupWorkspace($intent);

            return true;
        }

        if ($intent->kind === ContentCleanupIntent::KIND_CHAT) {
            $this->workspaceCleanup->cleanupChat($intent);

            return true;
        }

        return match ($intent->kind) {
            ContentCleanupIntent::KIND_PROJECT => $this->executeProject($intent),
            ContentCleanupIntent::KIND_COMPANY => $this->executeCompany($intent),
            default => throw new CleanupException('cleanup_target_invalid'),
        };
    }

    private function executeProject(ContentCleanupIntent $intent): bool
    {
        $projectId = (string) $intent->project_id;
        ($this->summaryCleanup ?? app(ImageSummaryCleanup::class))->purgeProject($projectId);

        $sharedPurge = $this->mediaCleanup->usesSharedPurge($projectId);
        if (! $sharedPurge && ! $this->dependenciesCompleted($intent)) {
            return false;
        }

        $this->mediaCleanup->purge($projectId);

        return ! $sharedPurge || $this->dependenciesCompleted($intent);
    }

    private function executeCompany(ContentCleanupIntent $intent): bool
    {
        return $this->dependenciesCompleted($intent);
    }

    private function dependenciesCompleted(ContentCleanupIntent $intent): bool
    {
        if ($intent->kind === ContentCleanupIntent::KIND_PROJECT) {
            return ContentCleanupIntent::query()
                ->where('kind', ContentCleanupIntent::KIND_WORKSPACE)
                ->where('project_id', $intent->project_id)
                ->where('status', '!=', ContentCleanupIntent::STATUS_COMPLETED)
                ->doesntExist();
        }

        if ($intent->kind === ContentCleanupIntent::KIND_COMPANY) {
            return ContentCleanupIntent::query()
                ->where('kind', ContentCleanupIntent::KIND_PROJECT)
                ->where('company_id', $intent->company_id)
                ->where('status', '!=', ContentCleanupIntent::STATUS_COMPLETED)
                ->doesntExist();
        }

        return true;
    }

    private function lockCutProjects(ContentCleanupIntent $intent): ?array
    {
        if (! in_array($intent->kind, [ContentCleanupIntent::KIND_PROJECT, ContentCleanupIntent::KIND_COMPANY], true)) {
            return [];
        }

        $company = DB::table('companies')->where('id', $intent->company_id)->sharedLock()->first(['deleted_at']);
        $companyCut = $intent->kind === ContentCleanupIntent::KIND_COMPANY;
        if ($company === null || ($companyCut && $company->deleted_at === null)) {
            return null;
        }

        $projects = DB::table('projects')->where('company_id', $intent->company_id)
            ->when(! $companyCut, fn ($query) => $query->where('id', $intent->project_id))
            ->orderBy('id')->sharedLock()->get(['id', 'deleted_at']);
        if ((! $companyCut && $projects->isEmpty()) || $projects->contains(fn ($project) => $project->deleted_at === null)) {
            return null;
        }

        return $projects->pluck('id')->all();
    }

    private function requiredChildrenCompleted(ContentCleanupIntent $intent, array $projects): bool
    {
        if ($projects === []) {
            return true;
        }

        if ($intent->kind === ContentCleanupIntent::KIND_COMPANY && ContentCleanupIntent::query()
            ->where('kind', ContentCleanupIntent::KIND_PROJECT)->where('company_id', $intent->company_id)
            ->whereIn('project_id', $projects)->where('status', ContentCleanupIntent::STATUS_COMPLETED)
            ->distinct()->count('project_id') !== count($projects)) {
            return false;
        }

        if (DB::table('image_generation_summaries')->whereIn('project_id', $projects)->exists()) {
            return false;
        }

        return DB::table('workspaces')->whereIn('project_id', $projects)->whereNotExists(function ($query): void {
            $query->selectRaw('1')->from('content_cleanup_intents')
                ->whereColumn('workspace_id', 'workspaces.id')->whereColumn('content_cleanup_intents.project_id', 'workspaces.project_id')
                ->where('kind', ContentCleanupIntent::KIND_WORKSPACE)->where('status', ContentCleanupIntent::STATUS_COMPLETED);
        })->doesntExist();
    }

    private function owns(?ContentCleanupIntent $intent, CleanupLease $lease): bool
    {
        return $intent !== null
            && $intent->status === ContentCleanupIntent::STATUS_PROCESSING
            && $intent->kind === $lease->intent->kind
            && $intent->company_id === $lease->intent->company_id
            && $intent->project_id === $lease->intent->project_id
            && (! in_array($intent->kind, [ContentCleanupIntent::KIND_PROJECT, ContentCleanupIntent::KIND_COMPANY], true)
                || $intent->started_at?->greaterThan(now()->subSeconds(self::PROCESSING_LEASE_SECONDS)))
            && $intent->attempts === $lease->attempt;
    }

    private function markPending(ContentCleanupIntent $intent, string $errorCode): void
    {
        $intent->forceFill([
            'status' => ContentCleanupIntent::STATUS_PENDING,
            'last_error_code' => $errorCode,
        ])->save();
    }

    private function alertWhenOverdue(ContentCleanupIntent $intent): void
    {
        if ($intent->deadline_at === null || $intent->deadline_at->greaterThan(now())) {
            return;
        }

        Log::warning('content_cleanup_overrun', [
            'intent_id' => $intent->getKey(),
            'kind' => $intent->kind,
            'overdue_seconds' => $intent->deadline_at->diffInSeconds(now()),
        ]);
    }
}
