<?php

declare(strict_types=1);

namespace App\Services\Media;

use App\Models\MediaStorageObject;
use DateTimeInterface;
use Illuminate\Support\Str;

final class MediaObjectJournal
{
    public const STATE_PENDING = 'pending';

    public const STATE_WRITTEN = 'written';

    public const STATE_DELETE_PENDING = 'delete_pending';

    public function __construct(
        private readonly MediaClock $clock,
    ) {}

    public function reserve(
        string $objectKind,
        string $scopeId,
        ?string $requestId,
        string $disk,
        string $objectKey,
    ): MediaStorageObject {
        $now = $this->clock->now();

        return MediaStorageObject::query()->create([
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
    }

    public function markWritten(MediaStorageObject $journal, string $writeToken, DateTimeInterface $writtenAt): bool
    {
        $affected = MediaStorageObject::query()
            ->whereKey($journal->getKey())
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
            })
            ->update([
                'delete_state' => self::STATE_WRITTEN,
                'written_at' => $writtenAt,
                'write_token' => null,
                'write_expires_at' => null,
                'updated_at' => $writtenAt,
            ]);

        return $affected === 1;
    }

    public function retainDeleteIntent(
        string $objectKind,
        string $scopeId,
        ?string $requestId,
        string $disk,
        string $objectKey,
        string $errorCode,
    ): void {
        $now = $this->clock->now();

        MediaStorageObject::query()->upsert(
            [[
                'id' => (new MediaStorageObject)->newUniqueId(),
                'object_kind' => $objectKind,
                'scope_id' => $scopeId,
                'request_id' => $requestId,
                'disk' => $disk,
                'object_key' => $objectKey,
                'delete_state' => self::STATE_DELETE_PENDING,
                'write_token' => null,
                'write_expires_at' => null,
                'reclaim_token' => null,
                'reclaim_expires_at' => null,
                'written_at' => $now,
                'delete_attempts' => 0,
                'last_attempt_at' => null,
                'next_attempt_at' => $now,
                'last_error_code' => $errorCode,
                'created_at' => $now,
                'updated_at' => $now,
            ]],
            ['disk', 'object_key'],
            [
                'object_kind',
                'scope_id',
                'request_id',
                'delete_state',
                'write_token',
                'write_expires_at',
                'reclaim_token',
                'reclaim_expires_at',
                'last_error_code',
                'next_attempt_at',
                'updated_at',
            ],
        );
    }

    public function writeLeaseSeconds(): int
    {
        return max(60, (int) config('envai.media.journal_write_lease_seconds', 300));
    }
}
