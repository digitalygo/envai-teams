<?php

declare(strict_types=1);

namespace App\Services\Media;

use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\MediaStorageObject;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\Billing\BillingLedger;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;
use RuntimeException;
use Throwable;

final class GenerationPurgeService
{
    private const int DEFAULT_BATCH = 100;

    public function __construct(
        private readonly StagedUploadService $stagedUploads,
        private readonly BillingLedger $billing,
    ) {}

    public function purgeExpiredRequests(?int $limit = null, ?string $projectId = null): int
    {
        $limit ??= self::DEFAULT_BATCH;

        $ids = ImageGenerationRequestRecord::query()
            ->when($projectId !== null, fn ($query) => $query->where('project_id', $projectId))
            ->whereRaw('expires_at <= clock_timestamp()')
            ->orderBy('expires_at')
            ->limit($limit)
            ->pluck('id');

        $purged = 0;

        foreach ($ids as $id) {
            if ($this->purgeExpiredRequest((string) $id, $projectId)) {
                $purged++;
            }
        }

        return $purged;
    }

    public function purgeExpiredRequest(string $requestId, ?string $projectId = null): bool
    {
        return DB::transaction(function () use ($requestId, $projectId): bool {
            $request = ImageGenerationRequestRecord::query()
                ->select(['id', 'project_id', 'api_key_id', 'status', 'submitted_at', 'billing_contribution_provenance'])
                ->whereKey($requestId)
                ->when($projectId !== null, fn ($query) => $query->where('project_id', $projectId))
                ->whereRaw('expires_at <= clock_timestamp()')
                ->lockForUpdate()
                ->first();

            if ($request === null) {
                return false;
            }

            if ($request->billing_contribution_provenance === null && $request->project_id && $request->api_key_id
                && ($request->status !== GenerationStatus::Accepted || $request->submitted_at !== null)) {
                app(MediaBillingAggregateService::class)->captureUnknown($request);
            }

            if (Schema::hasTable('billing_reservations')) {
                $this->billing->absorbMediaGeneration($requestId);
            }

            ImageUploadRecord::query()->where('request_id', $requestId)->orderBy('id')->lockForUpdate()->get(['id']);

            MediaStorageObject::query()
                ->where('request_id', $requestId)
                ->where('delete_state', MediaObjectJournal::STATE_WRITTEN)
                ->update([
                    'delete_state' => MediaObjectJournal::STATE_DELETE_PENDING,
                    'reclaim_token' => null,
                    'reclaim_expires_at' => null,
                    'next_attempt_at' => DB::raw("date_trunc('second', clock_timestamp())"),
                    'updated_at' => now(),
                ]);

            if (ImageGenerationRequestRecord::query()->whereKey($requestId)->delete() !== 1) {
                throw new RuntimeException('media_graph_delete_failed');
            }

            DB::afterCommit(function () use ($requestId): void {
                try {
                    $this->stagedUploads->deleteGenerationKey($requestId);
                } catch (Throwable) {
                }
            });

            return true;
        });
    }

    public function purgeExpiredUploads(?int $limit = null, ?string $projectId = null): int
    {
        $limit ??= self::DEFAULT_BATCH;

        $ids = ImageUploadRecord::query()
            ->when($projectId !== null, fn ($query) => $query->where('project_id', $projectId))
            ->whereNull('request_id')
            ->whereRaw('expires_at <= clock_timestamp()')
            ->orderBy('expires_at')
            ->limit($limit)
            ->pluck('id');

        $purged = 0;

        foreach ($ids as $id) {
            $uploadId = (string) $id;

            $deleted = DB::transaction(function () use ($uploadId, $projectId): bool {
                $upload = ImageUploadRecord::query()
                    ->select(['id', 'expires_at'])
                    ->whereKey($uploadId)
                    ->when($projectId !== null, fn ($query) => $query->where('project_id', $projectId))
                    ->whereNull('request_id')
                    ->whereRaw('expires_at <= clock_timestamp()')
                    ->lockForUpdate()
                    ->first();

                if ($upload === null) {
                    return false;
                }

                MediaStorageObject::query()
                    ->where('object_kind', 'staged_upload')
                    ->where('scope_id', (string) $upload->getKey())
                    ->where('delete_state', MediaObjectJournal::STATE_WRITTEN)
                    ->update([
                        'delete_state' => MediaObjectJournal::STATE_DELETE_PENDING,
                        'reclaim_token' => null,
                        'reclaim_expires_at' => null,
                        'next_attempt_at' => DB::raw("date_trunc('second', clock_timestamp())"),
                        'updated_at' => now(),
                    ]);

                ImageUploadRecord::query()
                    ->whereKey($upload->getKey())
                    ->delete();

                DB::afterCommit(function () use ($uploadId): void {
                    try {
                        $this->stagedUploads->deleteStagingKey($uploadId);
                    } catch (Throwable) {
                    }
                });

                return true;
            });

            if ($deleted) {
                $purged++;
            }
        }

        return $purged;
    }
}
