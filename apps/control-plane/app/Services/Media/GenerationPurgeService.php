<?php

declare(strict_types=1);

namespace App\Services\Media;

use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\MediaStorageObject;
use App\Services\Billing\BillingLedger;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;
use Throwable;

final class GenerationPurgeService
{
    private const int DEFAULT_BATCH = 100;

    public function __construct(
        private readonly StagedUploadService $stagedUploads,
        private readonly BillingLedger $billing,
    ) {}

    public function purgeExpiredRequests(?int $limit = null): int
    {
        $limit ??= self::DEFAULT_BATCH;

        $ids = ImageGenerationRequestRecord::query()
            ->whereRaw('expires_at <= clock_timestamp()')
            ->orderBy('expires_at')
            ->limit($limit)
            ->pluck('id');

        $purged = 0;

        foreach ($ids as $id) {
            $requestId = (string) $id;

            $deleted = DB::transaction(function () use ($requestId): bool {
                $request = ImageGenerationRequestRecord::query()
                    ->select(['id', 'expires_at'])
                    ->whereKey($requestId)
                    ->whereRaw('expires_at <= clock_timestamp()')
                    ->lockForUpdate()
                    ->first();

                if ($request === null) {
                    return false;
                }

                if (Schema::hasTable('billing_reservations')) {
                    $this->billing->absorbMediaGeneration((string) $request->getKey());
                }

                MediaStorageObject::query()
                    ->where('request_id', (string) $request->getKey())
                    ->where('delete_state', MediaObjectJournal::STATE_WRITTEN)
                    ->update([
                        'delete_state' => MediaObjectJournal::STATE_DELETE_PENDING,
                        'reclaim_token' => null,
                        'reclaim_expires_at' => null,
                        'next_attempt_at' => now(),
                        'updated_at' => now(),
                    ]);

                ImageGenerationRequestRecord::query()
                    ->whereKey($request->getKey())
                    ->delete();

                return true;
            });

            if (! $deleted) {
                continue;
            }

            $purged++;

            try {
                $this->stagedUploads->deleteGenerationKey($requestId);
            } catch (Throwable) {
            }
        }

        return $purged;
    }

    public function purgeExpiredUploads(?int $limit = null): int
    {
        $limit ??= self::DEFAULT_BATCH;

        $ids = ImageUploadRecord::query()
            ->whereNull('request_id')
            ->whereRaw('expires_at <= clock_timestamp()')
            ->orderBy('expires_at')
            ->limit($limit)
            ->pluck('id');

        $purged = 0;

        foreach ($ids as $id) {
            $uploadId = (string) $id;

            $deleted = DB::transaction(function () use ($uploadId): bool {
                $upload = ImageUploadRecord::query()
                    ->select(['id', 'expires_at'])
                    ->whereKey($uploadId)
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
                        'next_attempt_at' => now(),
                        'updated_at' => now(),
                    ]);

                ImageUploadRecord::query()
                    ->whereKey($upload->getKey())
                    ->delete();

                return true;
            });

            if (! $deleted) {
                continue;
            }

            $purged++;

            try {
                $this->stagedUploads->deleteStagingKey($uploadId);
            } catch (Throwable) {
            }
        }

        return $purged;
    }
}
