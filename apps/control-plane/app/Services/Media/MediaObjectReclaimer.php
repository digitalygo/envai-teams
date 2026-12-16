<?php

declare(strict_types=1);

namespace App\Services\Media;

use App\Models\MediaStorageObject;
use Illuminate\Filesystem\AwsS3V3Adapter;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;
use RuntimeException;
use Throwable;

final class MediaObjectReclaimer
{
    private const int DEFAULT_BATCH = 100;

    private const int MAX_BACKOFF_SECONDS = 3600;

    public function __construct(
        private readonly MediaClock $clock,
        private readonly MediaObjectLockOrder $lockOrder,
        private readonly MediaRemovalCoverage $coverage,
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
            ->whereRaw('(reclaim_token is null or reclaim_expires_at is null or reclaim_expires_at <= clock_timestamp())')
            ->whereRaw("(delete_state <> 'pending' or coalesce(write_expires_at, created_at) <= clock_timestamp() - make_interval(secs => ?))", [$this->pendingGraceSeconds()])
            ->whereRaw('not exists (select 1 from image_generation_requests r where r.id = media_storage_objects.request_id and r.expires_at > clock_timestamp())')
            ->whereRaw(<<<'SQL'
                not exists (
                    select 1 from image_uploads u left join image_generation_requests r on r.id = u.request_id
                    where media_storage_objects.object_kind = 'staged_upload' and u.id = media_storage_objects.scope_id
                    and ((u.request_id is null and u.status in ('uploading', 'ready') and u.expires_at > clock_timestamp())
                        or r.expires_at > clock_timestamp())
                )
                SQL)
            ->orderByRaw('coalesce(next_attempt_at, created_at)')
            ->orderBy('id')
            ->limit($limit)
            ->pluck('id');

        $reclaimed = 0;

        foreach ($ids as $id) {
            try {
                $claim = $this->claim((string) $id);

                if ($claim === null) {
                    continue;
                }

                [$journal, $token, $projectId] = $claim;
                $absent = $this->objectAbsent($journal, $projectId !== null);
                $reclaimed += $this->finalize($journal, $token, $absent, $projectId) ? 1 : 0;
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

            if ($journal === null || ($journal->send_state !== null && DB::transactionLevel() !== 1)) {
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

            $projectId = DB::table('pending_media_removals')->where('media_storage_object_id', $id)->value('project_id');

            return [$journal->refresh(), $token, $projectId];
        });
    }

    private function claimable(MediaStorageObject $journal, \DateTimeInterface $now): bool
    {
        if ($journal->next_attempt_at?->greaterThan($now)) {
            return false;
        }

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
                ->where(function ($query): void {
                    $query->where(function ($staging): void {
                        $staging->whereIn('status', ['uploading', 'ready'])->whereNull('request_id')->whereRaw('expires_at > clock_timestamp()');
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

    private function finalize(MediaStorageObject $claim, string $token, bool $absent, ?string $projectId): bool
    {
        return DB::transaction(function () use ($claim, $token, $absent, $projectId): bool {
            $journal = MediaStorageObject::query()
                ->whereKey($claim->getKey())
                ->lockForUpdate()
                ->first();

            if ($journal === null || $journal->reclaim_token !== $token || $claim->reclaim_token !== $token
                || $journal->object_kind !== $claim->object_kind || $journal->scope_id !== $claim->scope_id
                || $journal->request_id !== $claim->request_id
                || $journal->disk !== $claim->disk || $journal->object_key !== $claim->object_key
                || $journal->delete_state !== MediaObjectJournal::STATE_DELETE_PENDING
                || ! $journal->reclaim_expires_at?->greaterThan($this->clock->now())) {
                return false;
            }

            if ($absent && $claim->send_state === $journal->send_state
                && in_array($journal->send_state, [null, MediaObjectJournal::SEND_RESERVED, MediaObjectJournal::SEND_TERMINAL], true)) {
                if ($projectId !== null && DB::table('pending_media_removals')
                    ->where('media_storage_object_id', $journal->getKey())->where('project_id', $projectId)->delete() !== 1) {
                    throw new RuntimeException('Media removal reference missing.');
                }
                if (MediaStorageObject::query()->whereKey($journal->getKey())->delete() !== 1) {
                    throw new RuntimeException('Media removal did not commit.');
                }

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

    private function objectAbsent(MediaStorageObject $journal, bool $linked): bool
    {
        if ($journal->send_state === MediaObjectJournal::SEND_RESERVED) {
            return $linked;
        }

        try {
            $storage = Storage::disk($journal->disk);
            if ($linked && ! $this->coverage->qualified($journal->disk, $storage)) {
                return false;
            }
            if ($storage instanceof AwsS3V3Adapter) {
                return ! $linked && DB::transactionLevel() === 0 && MediaS3Operations::delete($storage, $journal->object_key);
            }
            $deleted = $storage->delete($journal->object_key) === true;
            if (! $linked) {
                return $deleted || $storage->exists($journal->object_key) === false;
            }

            return $journal->send_state === MediaObjectJournal::SEND_TERMINAL && $deleted && $storage->exists($journal->object_key) === false;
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
