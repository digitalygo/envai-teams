<?php

declare(strict_types=1);

use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Services\AI\Exceptions\UploadRehydrationException;
use App\Services\Media\Contracts\MediaKeyStore;
use App\Services\Media\MediaEncryptionService;
use App\Services\Media\StagedUploadService;
use App\Services\Media\UploadContentReader;
use Illuminate\Support\Facades\Storage;
use Tests\Support\InMemoryMediaKeyStore;

beforeEach(function (): void {
    Storage::fake('local');
    config()->set('envai.media.encryption_enabled', true);
    config()->set('filesystems.default', 'local');
    config()->set('envai.media.storage_prefix', 'media/v1/local');

    $this->keys = new InMemoryMediaKeyStore;
    app()->instance(MediaKeyStore::class, $this->keys);
    $this->reader = app(UploadContentReader::class);
    $this->stagedUploads = app(StagedUploadService::class);
    $this->cipher = app(MediaEncryptionService::class);
});

function readerPlainUpload(string $path = 'uploads/reader-plain.png'): ImageUploadRecord
{
    Storage::disk('local')->put($path, 'plain-bytes');

    $upload = new ImageUploadRecord;
    $upload->disk = 'local';
    $upload->file_path = $path;
    $upload->mime_type = 'image/png';
    $upload->size = 11;
    $upload->original_filename = 'reader.png';
    $upload->status = ImageUploadRecord::STATUS_READY;
    $upload->expires_at = now()->addHours(2);
    $upload->save();

    return $upload;
}

function readerEncryptedUpload(ImageUploadRecord $record, bool $bound, InMemoryMediaKeyStore $keys, StagedUploadService $stagedUploads, MediaEncryptionService $cipher): void
{
    $dataKey = $cipher->generateKey();
    $encrypted = $stagedUploads->encrypt('encrypted-bytes', (string) $record->getKey(), $record->file_path, 'reader.png', $dataKey);

    Storage::disk('local')->put($record->file_path, $encrypted['content']);

    $record->encryption_envelope = $encrypted['envelope'];
    $record->status = ImageUploadRecord::STATUS_READY;
    $record->expires_at = now()->addHours(2);
    $record->original_filename = '';
    $record->save();

    $keys->put('upload:'.$record->getKey(), $dataKey, now()->addHours(2));
}

it('reads an explicitly unencrypted upload', function (): void {
    $upload = readerPlainUpload();

    expect($this->reader->read($upload))->toBe('plain-bytes');
});

it('fails when the upload is not ready', function (): void {
    $upload = readerPlainUpload();
    $upload->update(['status' => ImageUploadRecord::STATUS_UPLOADING]);

    expect(fn () => $this->reader->read($upload))
        ->toThrow(UploadRehydrationException::class);
});

it('reports an expired unbound upload', function (): void {
    $upload = readerPlainUpload();
    $upload->update(['expires_at' => now()->subHour()]);

    expect(fn () => $this->reader->read($upload))
        ->toThrow(UploadRehydrationException::class);
});

it('fails when an encrypted record has no envelope', function (): void {
    $upload = new ImageUploadRecord;
    $upload->disk = 'local';
    $upload->file_path = 'uploads/reader-missing.enc';
    $upload->mime_type = 'image/png';
    $upload->size = 1;
    $upload->original_filename = 'reader.png';
    $upload->status = ImageUploadRecord::STATUS_READY;
    $upload->expires_at = now()->addHours(2);
    $upload->save();

    expect(fn () => $this->reader->read($upload))
        ->toThrow(UploadRehydrationException::class);
});

it('fails when a bound upload is read without its generation key', function (): void {
    $upload = readerPlainUpload();
    $upload->file_path = 'uploads/reader-bound.enc';
    $upload->save();
    readerEncryptedUpload($upload, true, $this->keys, $this->stagedUploads, $this->cipher);

    $request = new ImageGenerationRequestRecord;
    $request->model = 'test/model';
    $request->expires_at = now()->addHours(2);
    $request->save();
    $upload->update(['request_id' => $request->getKey()]);

    expect(fn () => $this->reader->read($upload->refresh(), (string) $request->getKey()))
        ->toThrow(UploadRehydrationException::class);
});

it('fails when a bound upload is read for another generation', function (): void {
    $upload = readerPlainUpload();
    $upload->file_path = 'uploads/reader-other.enc';
    $upload->save();
    readerEncryptedUpload($upload, true, $this->keys, $this->stagedUploads, $this->cipher);

    $request = new ImageGenerationRequestRecord;
    $request->model = 'test/model';
    $request->expires_at = now()->addHours(2);
    $request->save();
    $upload->update(['request_id' => $request->getKey()]);

    expect(fn () => $this->reader->read($upload->refresh(), 'igr_other'))
        ->toThrow(UploadRehydrationException::class);
});

it('reads an encrypted bound upload by unwrapping its data key', function (): void {
    $upload = readerPlainUpload();
    $upload->file_path = 'uploads/reader-bound-ok.enc';
    $upload->save();
    readerEncryptedUpload($upload, true, $this->keys, $this->stagedUploads, $this->cipher);

    $request = new ImageGenerationRequestRecord;
    $request->model = 'test/model';
    $request->expires_at = now()->addHours(2);
    $request->save();

    $generationKey = $this->cipher->generateKey();
    $this->keys->put('generation:'.$request->getKey(), $generationKey, now()->addHours(2));

    $dataKey = $this->keys->get('upload:'.$upload->getKey());
    $wrapped = $this->stagedUploads->wrapForGeneration($upload, $dataKey, $generationKey, (string) $request->getKey());
    $upload->update([
        'request_id' => $request->getKey(),
        'encryption_envelope' => $this->stagedUploads->withWrappedKey($upload->encryption_envelope, $wrapped),
    ]);

    expect($this->reader->read($upload->refresh(), (string) $request->getKey(), $generationKey))->toBe('encrypted-bytes');
});

it('fails when the stored object is missing', function (): void {
    $upload = readerPlainUpload();
    Storage::disk('local')->delete($upload->file_path);

    expect(fn () => $this->reader->read($upload))
        ->toThrow(UploadRehydrationException::class);
});
