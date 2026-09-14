<?php

declare(strict_types=1);

namespace App\Services\Media;

use App\Models\MediaStorageObject;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;
use Throwable;

final class MediaObjectReclaimer
{
    private const int DEFAULT_BATCH = 100;

    private const int MAX_BACKOFF_SECONDS = 3600;

    public function __construct(
        private readonly MediaClock $clock,
        private readonly MediaObjectLockOrder $lockOrder,
    ) {}

    public function reclaim(?int $limit = null): int
    {
        $limit ??= self::DEFAULT_BATCH;
        $now = $this->clock->now();

        $ids = MediaStorageObject::query()
            ->whereIn('delete_state', [
                MediaObjectJournal::STATE_DELETE_PENDING,
                MediaObjectJournal::STATE_PENDING,
                MediaObjectJournal::STATE_WRITTEN,
            ])
            ->where(function ($query) use ($now): void {
                $query->whereNull('next_attempt_at')->orWhere('next_attempt_at', '<=', $now);
            })
            ->orderBy('next_attempt_at')
            ->limit($limit)
            ->pluck('id');

        $reclaimed = 0;

        foreach ($ids as $id) {
            try {
                $claim = $this->claim((string) $id);

                if ($claim === null) {
                    continue;
                }

                [$journal, $token] = $claim;
                $absent = $this->objectAbsent($journal->disk, $journal->object_key);
                $reclaimed += $this->finalize($journal->getKey(), $token, $absent) ? 1 : 0;
            } catch (Throwable) {
                continue;
            }
        }

        return $reclaimed;
    }

    public function backlog(int $repeatedFailureThreshold = 3): array
    {
        $now = $this->clock->now();

        $row = DB::table('media_storage_objects')
            ->whereIn('delete_state', [
                MediaObjectJournal::STATE_DELETE_PENDING,
                MediaObjectJournal::STATE_PENDING,
                MediaObjectJournal::STATE_WRITTEN,
            ])
            ->selectRaw('count(*) as total')
            ->selectRaw('coalesce(sum(delete_attempts), 0) as delete_attempts')
            ->selectRaw('min(coalesce(last_attempt_at, created_at)) as oldest')
            ->selectRaw('count(*) filter (where delete_attempts >= ?) as repeated_failures', [$repeatedFailureThreshold])
            ->first();

        $total = (int) ($row->total ?? 0);
        $oldest = $row->oldest ?? null;

        return [
            'total' => $total,
            'oldest_overdue_seconds' => $oldest !== null ? (int) abs($now->diffInSeconds($oldest)) : 0,
            'delete_attempts' => (int) ($row->delete_attempts ?? 0),
            'repeated_failures' => (int) ($row->repeated_failures ?? 0),
        ];
    }

    private function claim(string $id): ?array
    {
        return DB::transaction(function () use ($id): ?array {
            $candidate = MediaStorageObject::query()
                ->select(['id', 'object_kind', 'scope_id', 'request_id'])
                ->whereKey($id)
                ->first();

            if ($candidate === null) {
                return null;
            }

            $this->lockOrder->lockLinkedParent($candidate);

            $journal = $this->lockOrder->lockJournalForClaim($id);

            if ($journal === null) {
                return null;
            }

            $now = $this->clock->now();

            if (! $this->claimable($journal, $now)) {
                return null;
            }

            $token = (string) Str::uuid();

            MediaStorageObject::query()
                ->whereKey($journal->getKey())
                ->update([
                    'delete_state' => MediaObjectJournal::STATE_DELETE_PENDING,
                    'reclaim_token' => $token,
                    'reclaim_expires_at' => $now->copy()->addSeconds($this->reclaimLeaseSeconds()),
                    'last_attempt_at' => $now,
                    'updated_at' => now(),
                ]);

            return [$journal->refresh(), $token];
        });
    }

    private function claimable(MediaStorageObject $journal, \DateTimeInterface $now): bool
    {
        if ($journal->reclaim_token !== null && $journal->reclaim_expires_at !== null && $journal->reclaim_expires_at->greaterThan($now)) {
            return false;
        }

        if ($this->linkedObjectActive($journal)) {
            return false;
        }

        if ($journal->delete_state === MediaObjectJournal::STATE_DELETE_PENDING
            || $journal->delete_state === MediaObjectJournal::STATE_WRITTEN) {
            return true;
        }

        if ($journal->delete_state !== MediaObjectJournal::STATE_PENDING) {
            return false;
        }

        $grace = $this->pendingGraceSeconds();

        if ($journal->write_expires_at !== null) {
            return $journal->write_expires_at->lessThanOrEqualTo($now->copy()->subSeconds($grace));
        }

        return $journal->created_at !== null && $journal->created_at->lessThanOrEqualTo($now->copy()->subSeconds($grace));
    }

    private function linkedObjectActive(MediaStorageObject $journal): bool
    {
        if ($journal->request_id !== null && $journal->request_id !== '') {
            return DB::table('image_generation_requests')
                ->where('id', $journal->request_id)
                ->whereRaw('expires_at > clock_timestamp()')
                ->exists();
        }

        if ($journal->object_kind === 'staged_upload' && $journal->scope_id !== null && $journal->scope_id !== '') {
            return DB::table('image_uploads')
                ->where('id', $journal->scope_id)
                ->whereRaw('expires_at > clock_timestamp()')
                ->where(function ($query): void {
                    $query->where(function ($staging): void {
                        $staging->whereIn('status', ['uploading', 'ready'])->whereNull('request_id');
                    })->orWhereExists(function ($sub): void {
                        $sub->selectRaw('1')
                            ->from('image_generation_requests')
                            ->whereColumn('image_generation_requests.id', 'image_uploads.request_id')
                            ->whereRaw('image_generation_requests.expires_at > clock_timestamp()');
                    });
                })
                ->exists();
        }

        return false;
    }

    private function finalize(mixed $id, string $token, bool $absent): bool
    {
        return DB::transaction(function () use ($id, $token, $absent): bool {
            $journal = MediaStorageObject::query()
                ->whereKey($id)
                ->lockForUpdate()
                ->first();

            if ($journal === null) {
                return false;
            }

            if ((string) $journal->reclaim_token !== $token) {
                return false;
            }

            if ($absent) {
                MediaStorageObject::query()->whereKey($journal->getKey())->delete();

                return true;
            }

            $attempts = (int) $journal->delete_attempts + 1;
            $now = $this->clock->now();

            MediaStorageObject::query()
                ->whereKey($journal->getKey())
                ->update([
                    'delete_state' => MediaObjectJournal::STATE_DELETE_PENDING,
                    'delete_attempts' => $attempts,
                    'last_attempt_at' => $now,
                    'next_attempt_at' => $now->copy()->addSeconds($this->backoffSeconds($attempts)),
                    'last_error_code' => 'object_delete_failed',
                    'reclaim_token' => null,
                    'reclaim_expires_at' => null,
                    'updated_at' => now(),
                ]);

            return false;
        });
    }

    private function objectAbsent(string $disk, string $objectKey): bool
    {
        try {
            $storage = Storage::disk($disk);

            if ($storage->delete($objectKey) === true) {
                return true;
            }

            return $storage->exists($objectKey) === false;
        } catch (Throwable) {
            return false;
        }
    }

    private function reclaimLeaseSeconds(): int
    {
        return max(30, (int) config('envai.media.journal_reclaim_lease_seconds', 120));
    }

    private function pendingGraceSeconds(): int
    {
        return max(0, (int) config('envai.media.journal_pending_grace_seconds', 900));
    }

    private function backoffSeconds(int $attempts): int
    {
        $exponent = min($attempts, 12);

        return min(self::MAX_BACKOFF_SECONDS, 2 ** $exponent);
    }
}
