<?php

declare(strict_types=1);

namespace App\Actions\v1\Image;

use App\Http\Requests\v1\Image\UploadRequest;
use App\Http\Resources\v1\Image\ImageUploadResource;
use App\Models\ImageUploadRecord;
use App\Models\User;
use App\Services\AI\Lifecycle\ImageStorageDiskResolver;
use Illuminate\Contracts\Cache\Lock;
use Illuminate\Contracts\Cache\LockTimeoutException;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\Storage;
use Illuminate\Validation\ValidationException;
use Lorisleiva\Actions\Concerns\AsAction;
use RuntimeException;
use Throwable;

final class Upload
{
    use AsAction;

    public function __construct(
        private readonly ImageStorageDiskResolver $diskResolver,
    ) {}

    public function handle(UploadedFile $file, ?User $user = null): ImageUploadRecord
    {
        if ($user === null) {
            return $this->store($file, null);
        }

        $userId = (string) $user->getAuthIdentifier();
        $quotaBytes = (int) config('envai.images.upload_quota_bytes');

        $lock = Cache::lock("image-upload-quota:{$userId}", (int) config('envai.images.upload_quota_lock_seconds'));

        try {
            $this->acquireQuotaLock($lock);

            $usedBytes = (int) ImageUploadRecord::query()
                ->where('user_id', $userId)
                ->where('expires_at', '>', now())
                ->sum('size');

            if ($usedBytes + $file->getSize() > $quotaBytes) {
                throw ValidationException::withMessages([
                    'file' => ['The upload storage quota has been exceeded.'],
                ]);
            }

            return $this->store($file, $userId);
        } finally {
            $lock->release();
        }
    }

    public function asController(UploadRequest $request): ImageUploadResource
    {
        $file = $request->file('file');
        assert($file instanceof UploadedFile);

        $record = $this->handle($file, $request->user());

        return new ImageUploadResource($record);
    }

    private function acquireQuotaLock(Lock $lock): void
    {
        try {
            $lock->block(5);
        } catch (LockTimeoutException) {
            throw ValidationException::withMessages([
                'file' => ['Upload temporarily unavailable, retry.'],
            ]);
        }
    }

    private function store(UploadedFile $file, ?string $userId): ImageUploadRecord
    {
        $disk = $this->diskResolver->uploadDisk();
        $filename = $file->hashName();
        $path = "uploads/{$filename}";

        try {
            $storage = Storage::disk($disk);
            $options = $this->privateVisibilityOptions($disk);

            $stored = $options === []
                ? $storage->putFileAs('uploads', $file, $filename)
                : $storage->putFileAs('uploads', $file, $filename, $options);

            if ($stored === false) {
                throw new RuntimeException("Failed to store image upload [{$path}] on disk [{$disk}].");
            }

            return ImageUploadRecord::query()->create([
                'user_id' => $userId,
                'disk' => $disk,
                'file_path' => $path,
                'mime_type' => $file->getMimeType(),
                'size' => $file->getSize(),
                'original_filename' => $file->getClientOriginalName(),
                'expires_at' => now()->addDay(),
            ]);
        } catch (Throwable $e) {
            $this->deleteQuietly($disk, $path);

            throw $e;
        }
    }

    private function deleteQuietly(string $disk, string $path): void
    {
        try {
            Storage::disk($disk)->delete($path);
        } catch (Throwable) {
        }
    }

    /**
     * @return array<string, string>
     */
    private function privateVisibilityOptions(string $disk): array
    {
        $driver = config("filesystems.disks.{$disk}.driver");

        return $driver === 's3' ? ['visibility' => 'private'] : [];
    }
}
