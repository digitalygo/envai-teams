<?php

declare(strict_types=1);

namespace App\Services\ChatAttachments;

use App\Jobs\CleanupProtectedOcr;
use App\Services\Cleanup\CleanupException;
use App\Services\Wiki\Conversion\ConversionException;
use App\Services\Wiki\Conversion\ConvertedDocument;
use App\Services\Wiki\RawObjectStore;
use Carbon\CarbonImmutable;
use Closure;
use Illuminate\Filesystem\AwsS3V3Adapter;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;

final class ProtectedOcrProviderInput
{
    public const int SUBMISSION_WINDOW_SECONDS = 360;

    public function __construct(private readonly RawObjectStore $objects, private readonly ProtectedOcrQueue $queue) {}

    public function store(#[\SensitiveParameter] array $locator, #[\SensitiveParameter] ConvertedDocument $document, Closure $validate, Closure $bind): array
    {
        $sha256 = $document->metadata['prepared_sha256'] ?? null;
        $bytes = $document->metadata['prepared_bytes'] ?? null;
        $mime = $document->metadata['provider_mime_type'] ?? null;
        $disk = $locator['storage_disk'] ?? null;
        if (! is_string($sha256) || preg_match('/^[0-9a-f]{64}$/D', $sha256) !== 1 || ! is_int($bytes) || $bytes < 1 || ! is_string($mime) || $mime === '' || ! is_string($disk) || $disk === '') {
            throw new ConversionException('protected_ocr_prepared_artifact_invalid');
        }
        $key = $this->key($locator, $sha256);
        try {
            $storage = Storage::disk($disk);
        } catch (\Throwable) {
            throw new ConversionException('protected_ocr_prepared_artifact_unavailable', true);
        }
        if (! app()->environment('testing') && ! $storage instanceof AwsS3V3Adapter) {
            throw new ConversionException('protected_ocr_prepared_artifact_unavailable', true);
        }
        $id = $locator['attempt_id'];
        DB::transaction(function () use ($id, $disk, $key, $locator, $validate): void {
            $validate();
            $now = $this->databaseNow();
            $expiry = min(CarbonImmutable::parse($locator['expires_at']), $now->addMinutes(20));
            if ($expiry->lessThanOrEqualTo($now->addSeconds(self::SUBMISSION_WINDOW_SECONDS))) {
                throw new ConversionException('protected_ocr_prepared_artifact_unavailable');
            }
            $inserted = DB::table('chat_protected_ocr_provider_objects')->insertOrIgnore([
                'attempt_id' => $id,
                'storage_disk' => $disk,
                'storage_key' => $key,
                'expires_at' => $expiry,
            ]);
            if ($inserted === 1) {
                $this->queue->push(new CleanupProtectedOcr($id), $expiry);
            }
        });

        return DB::transaction(function () use ($id, $disk, $key, $document, $sha256, $bytes, $mime, $validate, $bind): array {
            $validate();
            $record = DB::table('chat_protected_ocr_provider_objects')->where('attempt_id', $id)->lockForUpdate()->first();
            if ($record === null || $record->storage_disk !== $disk || $record->storage_key !== $key || CarbonImmutable::parse($record->expires_at)->lessThanOrEqualTo($this->databaseNow()->addSeconds(self::SUBMISSION_WINDOW_SECONDS))) {
                throw new ConversionException('protected_ocr_prepared_artifact_unavailable');
            }
            $stored = $this->objects->store($disk, $key, $document->path, $sha256, $bytes, $mime);

            return $bind([
                'storage_disk' => $disk,
                'prepared_storage_key' => $key,
                'prepared_storage_version_id' => $stored['version_id'],
            ]);
        });
    }

    public function temporaryUrl(string $attemptId, string $disk, string $key, ?string $version): string
    {
        $expiry = DB::table('chat_protected_ocr_provider_objects')->where('attempt_id', $attemptId)->where('storage_disk', $disk)->where('storage_key', $key)->value('expires_at');
        $now = $this->databaseNow();
        $seconds = min(900, max(self::SUBMISSION_WINDOW_SECONDS, (int) config('chat_attachments.protected_ocr_provider_url_seconds', 900)));
        $until = $expiry === null ? $now : min(CarbonImmutable::parse($expiry), $now->addSeconds($seconds));
        if ($until->lessThan($now->addSeconds(self::SUBMISSION_WINDOW_SECONDS))) {
            throw new ConversionException('protected_ocr_prepared_artifact_unavailable');
        }
        try {
            $url = Storage::disk($disk)->temporaryUrl($key, $until, $version === null ? [] : ['VersionId' => $version]);
        } catch (\Throwable) {
            throw new ConversionException('ocr_private_document_url_invalid');
        }
        if (parse_url($url, PHP_URL_SCHEME) !== 'https') {
            throw new ConversionException('ocr_private_document_url_invalid');
        }

        return $url;
    }

    public function forgetExpired(string $attemptId): bool
    {
        return $this->forget($attemptId, false);
    }

    public function purgeForParent(string $projectId, string $workspaceId, ?string $chatId = null): void
    {
        $ids = DB::table('chat_protected_ocr_provider_objects')->where('project_id', $projectId)->where('workspace_id', $workspaceId);
        if ($chatId !== null) {
            $ids->where('chat_id', $chatId);
        }
        $failed = false;
        foreach ($ids->orderBy('attempt_id')->pluck('attempt_id') as $id) {
            try {
                $this->forget($id, true);
            } catch (\Throwable) {
                $failed = true;
            }
        }
        if ($failed || $ids->exists()) {
            throw new CleanupException('protected_ocr_prepared_artifact_cleanup_pending');
        }
    }

    private function forget(string $attemptId, bool $force): bool
    {
        return DB::transaction(function () use ($attemptId, $force): bool {
            DB::table('chat_protected_ocr_attempts')->where('id', $attemptId)->lockForUpdate()->first(['id']);
            $query = DB::table('chat_protected_ocr_provider_objects')->where('attempt_id', $attemptId);
            $record = $query->lockForUpdate()->first();
            $now = $this->databaseNow();
            if ($record === null) {
                return true;
            }
            if (! $force && CarbonImmutable::parse($record->expires_at)->greaterThan($now)) {
                return false;
            }
            try {
                $this->objects->deleteAllVersions($record->storage_disk, $record->storage_key);
            } catch (\Throwable) {
                throw new ConversionException('protected_ocr_prepared_artifact_cleanup_pending', true);
            }
            DB::table('chat_protected_ocr_attempts')->where('id', $attemptId)->where('prepared_storage_key', $record->storage_key)->update([
                'prepared_storage_key' => null,
                'prepared_storage_version_id' => null,
                'prepared_object_pruned_at' => $now,
                'updated_at' => $now,
            ]);
            $query->delete();

            return true;
        });
    }

    private function databaseNow(): CarbonImmutable
    {
        return CarbonImmutable::parse(DB::scalar('SELECT clock_timestamp()'));
    }

    private function key(#[\SensitiveParameter] array $locator, string $sha256): string
    {
        foreach (['project_id', 'workspace_id', 'chat_id', 'input_id', 'attachment_id'] as $field) {
            $value = $locator[$field] ?? null;
            if (! is_string($value) || $value === '' || str_contains($value, "\0") || str_contains($value, '/')) {
                throw new ConversionException('protected_ocr_prepared_artifact_invalid');
            }
        }
        $revision = $locator['revision'] ?? null;
        if (! is_int($revision) || $revision < 1) {
            throw new ConversionException('protected_ocr_prepared_artifact_invalid');
        }

        return 'chat-protected-ocr/'.$locator['project_id'].'/'.$locator['workspace_id'].'/'.$locator['chat_id'].'/'.$locator['input_id'].'/'.$locator['attachment_id'].'/'.$revision.'/'.$sha256;
    }
}
