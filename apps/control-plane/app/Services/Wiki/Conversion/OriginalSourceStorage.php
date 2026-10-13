<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

use App\Models\WikiSource;
use Illuminate\Filesystem\AwsS3V3Adapter;
use Illuminate\Support\Facades\Storage;

class OriginalSourceStorage
{
    public function readStream(WikiSource $source)
    {
        $disk = Storage::disk($source->storage_disk);
        if ($source->storage_version_id === null) {
            return $disk->readStream($source->storage_key);
        }
        if (! $disk instanceof AwsS3V3Adapter) {
            throw new ConversionException('original_version_storage_unavailable', true);
        }
        $result = $disk->getClient()->getObject(['Bucket' => $disk->getConfig()['bucket'], 'Key' => $disk->path($source->storage_key), 'VersionId' => $source->storage_version_id]);

        return $result['Body']->detach();
    }

    public function temporaryUrl(WikiSource $source): string
    {
        return Storage::disk($source->storage_disk)->temporaryUrl($source->storage_key, now()->addMinutes(15), $source->storage_version_id === null ? [] : ['VersionId' => $source->storage_version_id]);
    }
}
