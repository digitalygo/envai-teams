<?php

declare(strict_types=1);

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Models\MediaStorageObject;
use App\Services\AI\Data\Responses\GeneratedImageData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Lifecycle\ArtifactStorageService;
use App\Services\Media\Contracts\MediaKeyStore;
use App\Services\Media\Exceptions\RetentionWindowClosedException;
use App\Services\Media\StagedUploadService;
use Illuminate\Contracts\Filesystem\Filesystem;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Facades\URL;
use Tests\Support\InMemoryMediaKeyStore;

beforeEach(function (): void {
    config()->set('envai.media.encryption_enabled', false);

    $this->keys = new InMemoryMediaKeyStore;
    app()->instance(MediaKeyStore::class, $this->keys);

    $this->makeAttempt = function (): ImageGenerationAttemptRecord {
        $record = ImageGenerationRequestRecord::factory()->create([
            'model' => 'test/model',
            'status' => GenerationStatus::Processing,
            'request_payload' => ['format' => 'png', 'prompt' => 'test'],
        ]);

        $attempt = new ImageGenerationAttemptRecord;
        $attempt->request_id = (string) $record->getKey();
        $attempt->attempt_number = 1;
        $attempt->status = GenerationStatus::Processing;
        $attempt->save();

        return $attempt;
    };

    $this->makeResponse = function (string $binary, string $mimeType = 'image/png'): ImageGenerationResponseData {
        return new ImageGenerationResponseData(
            model: 'test/model',
            provider: 'replicate',
            prompt: 'test',
            images: [
                new GeneratedImageData(
                    providerAssetId: 'asset-1',
                    mimeType: $mimeType,
                    binaryPayload: $binary,
                    sourceUrl: null,
                    format: 'png',
                ),
            ],
        );
    };
});

it('stores a raster payload journaled with an opaque descriptor and signed download url', function (): void {
    Storage::fake('s3');
    config()->set('filesystems.default', 's3');

    $attempt = ($this->makeAttempt)();
    $binary = base64_decode(validPngBase64());

    $files = app(ArtifactStorageService::class)->persistGeneratedImagesForAttempt(
        $attempt,
        ($this->makeResponse)($binary),
        null,
        $attempt->request->expires_at,
    );

    expect($files)->toHaveCount(1);
    expect($files[0]->artifactId)->toStartWith('art_');
    expect($files[0]->disk)->toBe('s3');
    expect($files[0]->mimeType)->toBe('image/png');
    expect($files[0]->objectKey)->toBe('media/v1/local/generations/'.$attempt->request_id.'/attempts/'.$attempt->getKey().'/outputs/'.$files[0]->artifactId.'.enc');
    expect($files[0]->size)->toBe(strlen($binary));
    expect($files[0]->envelope)->toBeNull();
    expect($files[0]->wrappedKey)->toBeNull();
    expect($files[0]->downloadUrl)->toContain('artifacts/download');
    expect($files[0]->downloadUrl)->toContain('generation='.$attempt->request_id);
    expect($files[0]->downloadUrl)->toContain('artifact='.$files[0]->artifactId);
    expect($files[0]->downloadUrl)->not->toContain('disk=');
    expect($files[0]->downloadUrl)->not->toContain('path=');

    Storage::disk('s3')->assertExists($files[0]->objectKey);

    $journal = MediaStorageObject::query()->where('object_key', $files[0]->objectKey)->firstOrFail();
    expect($journal->object_kind)->toBe(ArtifactStorageService::OBJECT_KIND);
    expect($journal->scope_id)->toBe((string) $attempt->getKey());
    expect($journal->request_id)->toBe((string) $attempt->request_id);
    expect($journal->written_at)->not->toBeNull();
});

it('rejects an oversized artifact before reserving the journal or touching storage', function (): void {
    Storage::fake('s3');
    config()->set('filesystems.default', 's3');

    $attempt = ($this->makeAttempt)();
    $binary = str_repeat('a', 50 * 1024 * 1024 + 1);

    expect(fn () => app(ArtifactStorageService::class)->persistGeneratedImagesForAttempt(
        $attempt,
        ($this->makeResponse)($binary),
        null,
        $attempt->request->expires_at,
    ))->toThrow(RuntimeException::class, 'exceeds the maximum stored object size');

    unset($binary);

    expect(MediaStorageObject::query()->count())->toBe(0);
    expect(Storage::disk('s3')->allFiles())->toBe([]);
});

it('rejects an artifact that exceeds the maximum only after format conversion', function (): void {
    Storage::fake('s3');
    config()->set('filesystems.default', 's3');
    config()->set('envai.media.max_object_bytes', 200);

    $image = imagecreatetruecolor(1, 1);
    imagefill($image, 0, 0, imagecolorallocate($image, 10, 20, 30));
    ob_start();
    imagepng($image, null, 9);
    $binary = (string) ob_get_clean();
    imagedestroy($image);

    expect(strlen($binary))->toBeLessThan(200);

    $attempt = ($this->makeAttempt)();

    expect(fn () => app(ArtifactStorageService::class)->persistGeneratedImagesForAttempt(
        $attempt,
        ($this->makeResponse)($binary),
        'jpeg',
        $attempt->request->expires_at,
    ))->toThrow(RuntimeException::class, 'exceeds the maximum stored object size');

    expect(MediaStorageObject::query()->count())->toBe(0);
    expect(Storage::disk('s3')->allFiles())->toBe([]);
});

it('stores ciphertext and a wrapped key when encryption is enabled', function (): void {
    Storage::fake('s3');
    config()->set('filesystems.default', 's3');

    $attempt = ($this->makeAttempt)();
    config()->set('envai.media.encryption_enabled', true);
    $binary = base64_decode(validPngBase64());

    $generationKey = random_bytes(32);
    $this->keys->put(StagedUploadService::generationKeyId((string) $attempt->request_id), $generationKey, $attempt->request->expires_at);

    $files = app(ArtifactStorageService::class)->persistGeneratedImagesForAttempt(
        $attempt,
        ($this->makeResponse)($binary),
        null,
        $attempt->request->expires_at,
    );

    expect($files[0]->envelope)->toBeArray();
    expect($files[0]->wrappedKey)->toBeString();
    expect(Storage::disk('s3')->get($files[0]->objectKey))->not->toBe($binary);
});

it('treats a false storage return as a failure and removes the partial object and journal', function (): void {
    config()->set('filesystems.default', 'public');

    $attempt = ($this->makeAttempt)();

    $disk = Mockery::mock(Filesystem::class);
    $disk->shouldReceive('put')->once()->andReturn(false);
    $disk->shouldReceive('delete')->once()->andReturnTrue();

    Storage::shouldReceive('disk')->with('public')->andReturn($disk);

    expect(fn () => app(ArtifactStorageService::class)->persistGeneratedImagesForAttempt(
        $attempt,
        ($this->makeResponse)(base64_decode(validPngBase64())),
        null,
        $attempt->request->expires_at,
    ))->toThrow(RuntimeException::class, 'Failed to store generated artifact');

    expect(MediaStorageObject::query()->count())->toBe(0);
});

it('retains the journal when the compensating delete is uncertain', function (): void {
    config()->set('filesystems.default', 'public');

    $attempt = ($this->makeAttempt)();

    $disk = Mockery::mock(Filesystem::class);
    $disk->shouldReceive('put')->once()->andThrow(new RuntimeException('s3 unavailable'));
    $disk->shouldReceive('delete')->once()->andThrow(new RuntimeException('delete uncertain'));

    Storage::shouldReceive('disk')->with('public')->andReturn($disk);

    expect(fn () => app(ArtifactStorageService::class)->persistGeneratedImagesForAttempt(
        $attempt,
        ($this->makeResponse)(base64_decode(validPngBase64())),
        null,
        $attempt->request->expires_at,
    ))->toThrow(RuntimeException::class, 's3 unavailable');

    $journal = MediaStorageObject::query()->firstOrFail();
    expect($journal->delete_state)->toBe('delete_pending');
    expect($journal->written_at)->toBeNull();
    expect($journal->last_error_code)->toBe('artifact_compensation_failed');
});

it('retains a missing legacy output from the original reservation when discard fails', function (): void {
    config()->set('filesystems.default', 'public');
    $attempt = ($this->makeAttempt)();
    $disk = Mockery::mock(Filesystem::class);
    $disk->shouldReceive('put')->once()->andReturnTrue();
    Storage::shouldReceive('disk')->with('public')->andReturn($disk);
    $storage = app(ArtifactStorageService::class);
    $files = $storage->persistGeneratedImagesForAttempt(
        $attempt,
        ($this->makeResponse)(base64_decode(validPngBase64())),
        null,
        $attempt->request->expires_at,
    );
    $journal = MediaStorageObject::query()->sole();
    $journal->delete();
    $disk->shouldReceive('delete')->once()->with($files[0]->objectKey)->andThrow(new RuntimeException('delete uncertain'));
    expect(fn () => $storage->deleteStored([clone $files[0]]))->toThrow(RuntimeException::class, 'Media reservation identity unavailable');
    $storage->deleteStored($files);
    $retry = MediaStorageObject::query()->sole();
    expect($retry->getKey())->toBe($journal->getKey())
        ->and($retry->send_state)->toBeNull()
        ->and($retry->scope_id)->toBe($attempt->getKey())
        ->and($retry->request_id)->toBe($attempt->request_id)
        ->and($retry->object_key)->toBe($files[0]->objectKey)
        ->and($retry->delete_state)->toBe('delete_pending')
        ->and($retry->last_error_code)->toBe('artifact_compensation_failed');
});

it('removes prior and current objects when a later output fails', function (): void {
    config()->set('filesystems.default', 'public');

    $attempt = ($this->makeAttempt)();
    $deleted = [];

    $disk = Mockery::mock(Filesystem::class);
    $disk->shouldReceive('put')->once()->andReturnTrue();
    $disk->shouldReceive('put')->once()->andReturn(false);
    $disk->shouldReceive('delete')->andReturnUsing(function (string $path) use (&$deleted): bool {
        $deleted[] = $path;

        return true;
    });

    Storage::shouldReceive('disk')->with('public')->andReturn($disk);

    $response = new ImageGenerationResponseData(
        model: 'test/model',
        provider: 'replicate',
        prompt: 'test',
        images: [
            new GeneratedImageData('asset-1', 'image/png', base64_decode(validPngBase64()), null, format: 'png'),
            new GeneratedImageData('asset-2', 'image/png', base64_decode(validPngBase64()), null, format: 'png'),
        ],
    );

    expect(fn () => app(ArtifactStorageService::class)->persistGeneratedImagesForAttempt(
        $attempt,
        $response,
        null,
        $attempt->request->expires_at,
    ))->toThrow(RuntimeException::class, 'Failed to store generated artifact');

    expect($deleted)->toHaveCount(2);
    expect(MediaStorageObject::query()->count())->toBe(0);
});

it('deletes the stored object when signed url creation fails', function (): void {
    Storage::fake('public');
    config()->set('filesystems.default', 'public');

    $attempt = ($this->makeAttempt)();

    URL::shouldReceive('temporarySignedRoute')->once()->andThrow(new RuntimeException('signing unavailable'));

    expect(fn () => app(ArtifactStorageService::class)->persistGeneratedImagesForAttempt(
        $attempt,
        ($this->makeResponse)(base64_decode(validPngBase64())),
        null,
        $attempt->request->expires_at,
    ))->toThrow(RuntimeException::class, 'signing unavailable');

    expect(Storage::disk('public')->allFiles())->toBe([]);
});

it('refuses to reserve when the generation is already expired', function (): void {
    Storage::fake('s3');
    config()->set('filesystems.default', 's3');

    $record = ImageGenerationRequestRecord::factory()->expired()->create([
        'model' => 'test/model',
    ]);

    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $record->getKey();
    $attempt->attempt_number = 1;
    $attempt->status = GenerationStatus::Processing;
    $attempt->save();

    expect(fn () => app(ArtifactStorageService::class)->persistGeneratedImagesForAttempt(
        $attempt,
        ($this->makeResponse)(base64_decode(validPngBase64())),
        null,
        $record->expires_at,
    ))->toThrow(RetentionWindowClosedException::class);

    expect(MediaStorageObject::query()->count())->toBe(0);
    expect(Storage::disk('s3')->allFiles())->toBe([]);
});

it('aborts after the provider download when the generation crosses its deadline mid-flight', function (): void {
    Storage::fake('s3');
    config()->set('filesystems.default', 's3');

    $record = ImageGenerationRequestRecord::factory()->expiringAt(now()->addSecond())->create([
        'model' => 'test/model',
    ]);

    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $record->getKey();
    $attempt->attempt_number = 1;
    $attempt->provider = 'replicate';
    $attempt->status = GenerationStatus::Processing;
    $attempt->save();

    Http::fake(function (): mixed {
        usleep(1_500_000);

        return Http::response(base64_decode(validPngBase64()), 200, ['Content-Type' => 'image/png']);
    });

    $response = new ImageGenerationResponseData(
        model: 'test/model',
        provider: 'replicate',
        prompt: 'test',
        images: [
            new GeneratedImageData('asset-1', 'image/png', null, 'https://replicate.delivery/asset.png', format: 'png'),
        ],
    );

    expect(fn () => app(ArtifactStorageService::class)->persistGeneratedImagesForAttempt(
        $attempt,
        $response,
        null,
        $record->expires_at,
    ))->toThrow(RetentionWindowClosedException::class);

    expect(MediaStorageObject::query()->count())->toBe(0);
    expect(Storage::disk('s3')->allFiles())->toBe([]);
});
