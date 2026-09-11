<?php

declare(strict_types=1);

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Responses\GeneratedImageData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Lifecycle\ArtifactStorageService;
use Illuminate\Contracts\Filesystem\Filesystem;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Facades\URL;

beforeEach(function (): void {
    $this->makeRecord = function (): ImageGenerationRequestRecord {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'test/model';
        $record->status = GenerationStatus::Processing;
        $record->request_payload = ['format' => 'png', 'prompt' => 'test'];
        $record->save();

        return $record;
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

it('stores a raster payload on the configured artifact disk with a signed download url', function (): void {
    Storage::fake('s3');
    config()->set('envai.images.artifact_disk', 's3');

    $record = ($this->makeRecord)();
    $binary = base64_decode(validPngBase64());

    $files = app(ArtifactStorageService::class)->persistGeneratedImages(
        $record,
        ($this->makeResponse)($binary),
        null,
        now()->addDay(),
    );

    expect($files)->toHaveCount(1);
    expect($files[0]->disk)->toBe('s3');
    expect($files[0]->mimeType)->toBe('image/png');
    expect($files[0]->path)->toBe("generated/{$record->getKey()}/{$record->getKey()}_0.png");
    expect($files[0]->size)->toBeGreaterThan(0);
    expect($files[0]->downloadUrl)->toContain('artifacts/download');
    expect($files[0]->downloadUrl)->toContain('disk=s3');
    expect($files[0]->downloadUrl)->toContain('signature=');

    Storage::disk('s3')->assertExists($files[0]->path);
});

it('stores an svg payload on the configured private artifact disk with a signed download url', function (): void {
    Storage::fake('s3');
    config()->set('envai.images.artifact_disk', 's3');
    config()->set('envai.images.private_artifact_disk', 's3');

    $record = ($this->makeRecord)();
    $svg = '<svg xmlns="http://www.w3.org/2000/svg"><rect width="10" height="10"/></svg>';

    $files = app(ArtifactStorageService::class)->persistGeneratedImages(
        $record,
        ($this->makeResponse)($svg, 'image/svg+xml'),
        'svg',
        now()->addDay(),
    );

    expect($files)->toHaveCount(1);
    expect($files[0]->disk)->toBe('s3');
    expect($files[0]->mimeType)->toBe('image/svg+xml');
    expect(str_ends_with($files[0]->path, '.svg'))->toBeTrue();
    expect($files[0]->downloadUrl)->toContain('artifacts/download');
    expect($files[0]->downloadUrl)->toContain('disk=s3');
    expect($files[0]->downloadUrl)->toContain('signature=');

    Storage::disk('s3')->assertExists($files[0]->path);
});

it('treats a false storage return as a failure and removes the partial object', function (): void {
    config()->set('envai.images.artifact_disk', 'public');

    $record = ($this->makeRecord)();
    $path = "generated/{$record->getKey()}/{$record->getKey()}_0.png";
    $deleted = [];

    $disk = Mockery::mock(Filesystem::class);
    $disk->shouldReceive('put')->once()->andReturn(false);
    $disk->shouldReceive('delete')->once()->with($path)->andReturnUsing(function (string $deletedPath) use (&$deleted): bool {
        $deleted[] = $deletedPath;

        return true;
    });

    Storage::shouldReceive('disk')->with('public')->andReturn($disk);

    expect(fn () => app(ArtifactStorageService::class)->persistGeneratedImages(
        $record,
        ($this->makeResponse)(base64_decode(validPngBase64())),
        null,
        now()->addDay(),
    ))->toThrow(RuntimeException::class, 'Failed to store generated artifact');

    expect($deleted)->toBe([$path]);
});

it('treats a storage exception as a failure and removes the partial object', function (): void {
    config()->set('envai.images.artifact_disk', 'public');

    $record = ($this->makeRecord)();
    $path = "generated/{$record->getKey()}/{$record->getKey()}_0.png";
    $deleted = [];

    $disk = Mockery::mock(Filesystem::class);
    $disk->shouldReceive('put')->once()->andThrow(new RuntimeException('s3 unavailable'));
    $disk->shouldReceive('delete')->once()->with($path)->andReturnUsing(function (string $deletedPath) use (&$deleted): bool {
        $deleted[] = $deletedPath;

        return true;
    });

    Storage::shouldReceive('disk')->with('public')->andReturn($disk);

    expect(fn () => app(ArtifactStorageService::class)->persistGeneratedImages(
        $record,
        ($this->makeResponse)(base64_decode(validPngBase64())),
        null,
        now()->addDay(),
    ))->toThrow(RuntimeException::class, 's3 unavailable');

    expect($deleted)->toBe([$path]);
});

it('treats a failure while resolving the stored size as a failure and removes the object', function (): void {
    config()->set('envai.images.artifact_disk', 'public');

    $record = ($this->makeRecord)();
    $path = "generated/{$record->getKey()}/{$record->getKey()}_0.png";
    $deleted = [];

    $disk = Mockery::mock(Filesystem::class);
    $disk->shouldReceive('put')->once()->andReturnTrue();
    $disk->shouldReceive('size')->once()->andThrow(new RuntimeException('size unavailable'));
    $disk->shouldReceive('delete')->once()->with($path)->andReturnUsing(function (string $deletedPath) use (&$deleted): bool {
        $deleted[] = $deletedPath;

        return true;
    });

    Storage::shouldReceive('disk')->with('public')->andReturn($disk);

    expect(fn () => app(ArtifactStorageService::class)->persistGeneratedImages(
        $record,
        ($this->makeResponse)(base64_decode(validPngBase64())),
        null,
        now()->addDay(),
    ))->toThrow(RuntimeException::class, 'size unavailable');

    expect($deleted)->toBe([$path]);
});

it('preserves the original size exception when the compensating delete also throws', function (): void {
    config()->set('envai.images.artifact_disk', 'public');

    $record = ($this->makeRecord)();
    $path = "generated/{$record->getKey()}/{$record->getKey()}_0.png";

    $disk = Mockery::mock(Filesystem::class);
    $disk->shouldReceive('put')->once()->andReturnTrue();
    $disk->shouldReceive('size')->once()->andThrow(new RuntimeException('size unavailable'));
    $disk->shouldReceive('delete')->once()->with($path)->andThrow(new RuntimeException('delete unavailable'));

    Storage::shouldReceive('disk')->with('public')->andReturn($disk);

    expect(fn () => app(ArtifactStorageService::class)->persistGeneratedImages(
        $record,
        ($this->makeResponse)(base64_decode(validPngBase64())),
        null,
        now()->addDay(),
    ))->toThrow(RuntimeException::class, 'size unavailable');
});

it('deletes the stored object when signed url creation fails and preserves the original exception', function (): void {
    Storage::fake('public');
    config()->set('envai.images.artifact_disk', 'public');

    $record = ($this->makeRecord)();
    $path = "generated/{$record->getKey()}/{$record->getKey()}_0.png";

    URL::shouldReceive('temporarySignedRoute')->once()->andThrow(new RuntimeException('signing unavailable'));

    expect(fn () => app(ArtifactStorageService::class)->persistGeneratedImages(
        $record,
        ($this->makeResponse)(base64_decode(validPngBase64())),
        null,
        now()->addDay(),
    ))->toThrow(RuntimeException::class, 'signing unavailable');

    Storage::disk('public')->assertMissing($path);
});

it('deletes the current and earlier objects when the second signed url creation fails', function (): void {
    Storage::fake('public');
    config()->set('envai.images.artifact_disk', 'public');

    $record = ($this->makeRecord)();
    $prefix = "generated/{$record->getKey()}/{$record->getKey()}";

    $calls = 0;
    URL::shouldReceive('temporarySignedRoute')->andReturnUsing(function () use (&$calls): string {
        $calls++;

        if ($calls === 2) {
            throw new RuntimeException('signing unavailable');
        }

        return '/api/v1/artifacts/download?signature=stub';
    });

    $response = new ImageGenerationResponseData(
        model: 'test/model',
        provider: 'replicate',
        prompt: 'test',
        images: [
            new GeneratedImageData('asset-1', 'image/png', base64_decode(validPngBase64()), null, format: 'png'),
            new GeneratedImageData('asset-2', 'image/png', base64_decode(validPngBase64()), null, format: 'png'),
        ],
    );

    expect(fn () => app(ArtifactStorageService::class)->persistGeneratedImages(
        $record,
        $response,
        null,
        now()->addDay(),
    ))->toThrow(RuntimeException::class, 'signing unavailable');

    Storage::disk('public')->assertMissing("{$prefix}_0.png");
    Storage::disk('public')->assertMissing("{$prefix}_1.png");
});

it('stores raster artifacts on s3 with explicit private visibility', function (): void {
    config()->set('envai.images.artifact_disk', 's3');

    $record = ($this->makeRecord)();

    $disk = Mockery::mock(Filesystem::class);
    $disk->shouldReceive('put')
        ->once()
        ->with(Mockery::on(fn (string $path): bool => str_ends_with($path, '_0.png')), Mockery::any(), ['visibility' => 'private'])
        ->andReturnTrue();
    $disk->shouldReceive('size')->once()->andReturn(12);

    Storage::shouldReceive('disk')->with('s3')->andReturn($disk);

    $files = app(ArtifactStorageService::class)->persistGeneratedImages(
        $record,
        ($this->makeResponse)(base64_decode(validPngBase64())),
        null,
        now()->addDay(),
    );

    expect($files)->toHaveCount(1);
    expect($files[0]->disk)->toBe('s3');
});

it('removes already stored files when a later output fails', function (): void {
    config()->set('envai.images.artifact_disk', 'public');

    $record = ($this->makeRecord)();
    $prefix = "generated/{$record->getKey()}/{$record->getKey()}";
    $deleted = [];

    $disk = Mockery::mock(Filesystem::class);
    $disk->shouldReceive('put')->with(Mockery::on(fn (string $path): bool => str_ends_with($path, '_0.png')), Mockery::any())->once()->andReturnTrue();
    $disk->shouldReceive('put')->with(Mockery::on(fn (string $path): bool => str_ends_with($path, '_1.png')), Mockery::any())->once()->andReturn(false);
    $disk->shouldReceive('size')->once()->andReturn(12);
    $disk->shouldReceive('delete')->andReturnUsing(function (string $deletedPath) use (&$deleted): bool {
        $deleted[] = $deletedPath;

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

    expect(fn () => app(ArtifactStorageService::class)->persistGeneratedImages(
        $record,
        $response,
        null,
        now()->addDay(),
    ))->toThrow(RuntimeException::class, 'Failed to store generated artifact');

    sort($deleted);

    expect($deleted)->toBe([
        "{$prefix}_0.png",
        "{$prefix}_1.png",
    ]);
});
