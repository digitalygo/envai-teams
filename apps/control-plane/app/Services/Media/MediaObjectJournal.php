<?php

declare(strict_types=1);

namespace App\Services\Media;

use App\Models\ImageUploadRecord;
use App\Models\MediaStorageObject;
use App\Services\Media\Exceptions\RetentionWindowClosedException;
use App\Services\Tenancy\TenantLocks;
use Aws\CommandInterface;
use Aws\Middleware;
use DateTimeInterface;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Filesystem\AwsS3V3Adapter;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;
use RuntimeException;
use Throwable;

final class MediaObjectJournal
{
    public const STATE_PENDING = 'pending';

    public const STATE_WRITTEN = 'written';

    public const STATE_DELETE_PENDING = 'delete_pending';

    public const SEND_RESERVED = 'reserved';

    public const SEND_UNKNOWN = 'unknown';

    public const SEND_TERMINAL = 'terminal';

    public function __construct(
        private readonly MediaClock $clock,
        private readonly TenantLocks $locks,
        private readonly MediaRemovalCoverage $coverage,
    ) {}

    public function reserveUpload(string $projectId, callable $createUpload): array
    {
        return DB::transaction(function () use ($projectId, $createUpload): array {
            $this->lockTenant($projectId);
            $upload = $createUpload();
            $journal = $this->create('staged_upload', (string) $upload->getKey(), null, $upload->disk, $upload->file_path, $projectId);

            return [$upload, $journal];
        });
    }

    public function reserveOutput(string $attemptId, string $requestId, string $disk): array
    {
        return DB::transaction(function () use ($attemptId, $requestId, $disk): array {
            $projectId = (string) $this->parent($attemptId, $requestId)->value('project_id');
            $this->lockTenant($projectId);
            $artifactId = 'art_'.strtolower((string) Str::ulid());
            $objectKey = ManagedMediaObjectKey::generatedOutput($requestId, $attemptId, $artifactId);

            return [$this->create('generated_output', $attemptId, $requestId, $disk, $objectKey, $projectId), $artifactId];
        });
    }

    private function lockTenant(string $projectId): void
    {
        if (! $this->locks->lockLiveMediaProject($projectId)) {
            throw new RetentionWindowClosedException('The generation window is closed.');
        }
    }

    private function parent(string $scopeId, ?string $requestId): \Illuminate\Database\Query\Builder
    {
        if ($requestId !== null) {
            return DB::table('image_generation_requests')->where('id', $requestId);
        }

        return DB::table('image_uploads')->where('id', $scopeId)->whereNull('request_id')
            ->where('status', ImageUploadRecord::STATUS_UPLOADING);
    }

    private function lockParent(string $scopeId, ?string $requestId, string $projectId, string $disk, string $objectKey): void
    {
        $parent = $this->parent($scopeId, $requestId)->where('project_id', $projectId)
            ->when($requestId === null, fn ($query) => $query->where('disk', $disk)->where('file_path', $objectKey))
            ->lockForUpdate()->first(['id']);
        if ($parent === null || ! $this->parent($scopeId, $requestId)->whereRaw('expires_at > clock_timestamp()')->exists()) {
            throw new RetentionWindowClosedException('The generation window is closed.');
        }
    }

    private function create(string $objectKind, string $scopeId, ?string $requestId, string $disk, string $objectKey, string $projectId): MediaStorageObject
    {
        $this->lockParent($scopeId, $requestId, $projectId, $disk, $objectKey);
        $covered = $this->coverage->admitting($projectId);
        $now = $this->clock->now();
        $journal = new MediaStorageObject([
            'object_kind' => $objectKind,
            'scope_id' => $scopeId,
            'request_id' => $requestId,
            'disk' => $disk,
            'object_key' => $objectKey,
            'delete_state' => self::STATE_PENDING,
            'write_token' => (string) Str::uuid(),
            'write_expires_at' => $now->copy()->addSeconds($this->writeLeaseSeconds()),
            'written_at' => null,
        ]);
        if ($covered) {
            $journal->send_state = self::SEND_RESERVED;
        }
        if (! $journal->save()) {
            throw new RuntimeException('Media reservation failed.');
        }
        if ($covered) {
            try {
                $inserted = DB::table('pending_media_removals')->insert([
                    'media_storage_object_id' => $journal->getKey(),
                    'project_id' => $projectId,
                ]);
            } catch (Throwable) {
                $inserted = false;
            }
            if (! $inserted) {
                throw new RuntimeException('Media reservation failed.');
            }
        }

        return $journal;
    }

    public function put(MediaStorageObject $journal, string $payload): void
    {
        $storage = Storage::disk($journal->disk);
        $s3 = $storage instanceof AwsS3V3Adapter;
        $tracked = $s3 || $journal->send_state !== null;
        if ($tracked && (DB::transactionLevel() !== 0 || (! $s3 && ! $this->coverage->qualified($journal->disk, $storage)))) {
            throw new RuntimeException('Media write not qualified.');
        }

        DB::transaction(function () use ($journal, $s3, $tracked): void {
            $projectId = (string) $this->parent($journal->scope_id, $journal->request_id)->value('project_id');
            $this->lockTenant($projectId);
            $this->lockParent($journal->scope_id, $journal->request_id, $projectId, $journal->disk, $journal->object_key);
            $locked = $this->identity($journal)->lockForUpdate()->first();
            $expected = $tracked && ! $s3 ? self::SEND_RESERVED : null;
            if ($locked === null || $locked->send_state !== $expected || ! $this->coverage->matches($locked, $projectId)) {
                throw new RetentionWindowClosedException('The generation window is closed.');
            }
            $writable = $this->writable($journal, (string) $journal->write_token)->where('send_state', $expected);
            if (! $tracked) {
                if (! $writable->exists()) {
                    throw new RetentionWindowClosedException('The generation window is closed.');
                }

                return;
            }
            if ($writable->update(['send_state' => self::SEND_UNKNOWN]) !== 1) {
                throw new RetentionWindowClosedException('The generation window is closed.');
            }
            $journal->send_state = self::SEND_UNKNOWN;
            $journal->syncOriginalAttribute('send_state');
        });

        $stored = $s3 ? $this->putOnce($storage, $journal->object_key, $payload) : $storage->put($journal->object_key, $payload);
        if ($stored !== true) {
            throw new RuntimeException($journal->request_id === null ? 'Failed to store image upload.' : 'Failed to store generated artifact.');
        }

        if ($tracked) {
            if ($this->identity($journal)->where('write_token', $journal->write_token)
                ->where('send_state', self::SEND_UNKNOWN)->update(['send_state' => self::SEND_TERMINAL]) !== 1) {
                throw new RuntimeException('Media write confirmation failed.');
            }
            $journal->send_state = self::SEND_TERMINAL;
            $journal->syncOriginalAttribute('send_state');
        }
    }

    private function putOnce(AwsS3V3Adapter $storage, string $key, string $payload): bool
    {
        $attempts = 0;
        $stored = $storage->put($key, $payload, [
            'before_upload' => static function (CommandInterface $command) use (&$attempts): void {
                if ($command->getName() !== 'PutObject') {
                    throw new RuntimeException('Unexpected media upload command.');
                }
                $command['@retries'] = 0;
                $command['@http']['allow_redirects'] = false;
                $command->getHandlerList()->appendAttempt(Middleware::tap(static function () use (&$attempts): void {
                    if (++$attempts !== 1) {
                        throw new RuntimeException('Repeated media upload attempt.');
                    }
                }));
            },
        ]);

        return $stored === true && $attempts === 1;
    }

    private function identity(MediaStorageObject $journal): Builder
    {
        return MediaStorageObject::query()->whereKey($journal->getKey())
            ->where('object_kind', $journal->object_kind)->where('scope_id', $journal->scope_id)
            ->where('request_id', $journal->request_id)->where('disk', $journal->disk)->where('object_key', $journal->object_key);
    }

    private function writable(MediaStorageObject $journal, string $writeToken): Builder
    {
        return $this->identity($journal)
            ->where('delete_state', self::STATE_PENDING)
            ->where('write_token', $writeToken)
            ->whereRaw('write_expires_at > clock_timestamp()')
            ->where(function ($query): void {
                $query->whereExists(function ($sub): void {
                    $sub->selectRaw('1')
                        ->from('image_generation_requests')
                        ->whereColumn('image_generation_requests.id', 'media_storage_objects.request_id')
                        ->whereRaw('image_generation_requests.expires_at > clock_timestamp()');
                })->orWhere(function ($staged): void {
                    $staged->where('object_kind', 'staged_upload')
                        ->whereExists(function ($sub): void {
                            $sub->selectRaw('1')
                                ->from('image_uploads')
                                ->whereColumn('image_uploads.id', 'media_storage_objects.scope_id')
                                ->whereIn('image_uploads.status', ['uploading', 'ready'])
                                ->whereNull('image_uploads.request_id')
                                ->whereRaw('image_uploads.expires_at > clock_timestamp()');
                        });
                });
            });
    }

    public function markWritten(MediaStorageObject $journal, string $writeToken, DateTimeInterface $writtenAt): bool
    {
        return $this->writable($journal, $writeToken)
            ->where(fn ($query) => $query->whereNull('send_state')->orWhere('send_state', self::SEND_TERMINAL))
            ->update([
                'delete_state' => self::STATE_WRITTEN,
                'written_at' => $writtenAt,
                'write_token' => null,
                'write_expires_at' => null,
                'updated_at' => $writtenAt,
            ]) === 1;
    }

    public function retainDeleteIntent(MediaStorageObject $journal, string $errorCode): void
    {
        $legacy = $journal->send_state === null;
        $updated = $this->identity($journal)->whereNull('reclaim_token')
            ->when($legacy, fn ($query) => $query->whereNull('send_state'), fn ($query) => $query->whereNotNull('send_state'))
            ->whereIn('delete_state', [self::STATE_PENDING, self::STATE_WRITTEN])
            ->update([
                'delete_state' => self::STATE_DELETE_PENDING,
                'write_token' => DB::raw("CASE WHEN send_state = 'unknown' THEN write_token END"),
                'write_expires_at' => null,
                'next_attempt_at' => $this->clock->now(),
                'last_error_code' => $errorCode,
            ]);

        if ($legacy && $updated === 0) {
            $this->ensureLegacyIntent($journal, $errorCode);
        }
    }

    public function ensureLegacyIntent(MediaStorageObject $journal, string $errorCode): bool
    {
        if (! $journal->wasRecentlyCreated || $journal->send_state !== null
            || $journal->isDirty(['id', 'object_kind', 'scope_id', 'request_id', 'disk', 'object_key', 'send_state'])) {
            throw new RuntimeException('Media reservation identity unavailable.');
        }

        return DB::transaction(function () use ($journal, $errorCode): bool {
            $existing = $this->lockLegacyIntent($journal, $errorCode);
            if ($existing->reclaim_token !== null || $existing->delete_state !== self::STATE_DELETE_PENDING) {
                return $existing->update([
                    'delete_state' => self::STATE_DELETE_PENDING,
                    'write_token' => null,
                    'write_expires_at' => null,
                    'reclaim_token' => null,
                    'reclaim_expires_at' => null,
                    'next_attempt_at' => $this->clock->now(),
                    'last_error_code' => $errorCode,
                ]);
            }

            return true;
        });
    }

    private function lockLegacyIntent(MediaStorageObject $journal, string $errorCode): MediaStorageObject
    {
        $identity = $this->identity($journal)->whereNull('send_state')->lockForUpdate();
        $existing = $identity->first();
        if ($existing === null) {
            $now = $this->clock->now();
            DB::table('media_storage_objects')->insertOrIgnore([
                'id' => $journal->getKey(),
                'object_kind' => $journal->object_kind,
                'scope_id' => $journal->scope_id,
                'request_id' => $journal->request_id,
                'disk' => $journal->disk,
                'object_key' => $journal->object_key,
                'delete_state' => self::STATE_DELETE_PENDING,
                'next_attempt_at' => $now,
                'last_error_code' => $errorCode,
                'created_at' => $now,
                'updated_at' => $now,
            ]);
            $existing = $identity->first();
        }
        if ($existing === null || DB::table('pending_media_removals')->where('media_storage_object_id', $journal->getKey())->exists()) {
            throw new RuntimeException('Media reservation identity mismatch.');
        }

        return $existing;
    }

    public function writeLeaseSeconds(): int
    {
        return max(60, (int) config('envai.media.journal_write_lease_seconds', 300));
    }
}
