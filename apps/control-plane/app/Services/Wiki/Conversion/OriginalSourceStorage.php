<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

use App\Models\ConversionSource;
use App\Services\Wiki\RawObjectStore;
use Illuminate\Filesystem\AwsS3V3Adapter;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;

class OriginalSourceStorage
{
    public function preparedUrl(ConversionSource $source, ConvertedDocument $document): string
    {
        $key = 'conversion-prepared/'.$source->workspace_id.'/'.$source->id.'/'.$document->checksum().'.pdf';
        $stored = DB::transaction(function () use ($source, $key, $document): array {
            ConversionOwner::lock($source);
            $current = $source->newQuery()->lockForUpdate()->findOrFail($source->id);
            if (app(ConversionClaims::class)->withdrawn($current)) {
                throw new ConversionException('source_withdrawn');
            }
            $stored = app(RawObjectStore::class)->store($source->storage_disk, $key, $document->path, $document->checksum(), $document->bytes(), 'application/pdf');
            $metadata = $current->metadata;
            $metadata['prepared_objects'][$key] = $stored['version_id'];
            $current->update(['metadata' => $metadata]);

            return $stored;
        });

        return Storage::disk($source->storage_disk)->temporaryUrl($key, now()->addMinutes(15), $stored['version_id'] === null ? [] : ['VersionId' => $stored['version_id']]);
    }

    public function readStream(ConversionSource $source)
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

    public function temporaryUrl(ConversionSource $source): string
    {
        return Storage::disk($source->storage_disk)->temporaryUrl($source->storage_key, now()->addMinutes(15), $source->storage_version_id === null ? [] : ['VersionId' => $source->storage_version_id]);
    }
}
