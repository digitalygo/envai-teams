<?php

declare(strict_types=1);

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Responses\GeneratedImageData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Lifecycle\ArtifactStorageService;
use App\Services\Media\Contracts\MediaKeyStore;
use App\Services\Media\StagedUploadService;
use Illuminate\Contracts\Filesystem\Filesystem;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Facades\URL;
use Tests\Support\InMemoryMediaKeyStore;

beforeEach(function (): void {
    Storage::fake('local');
    config()->set('filesystems.default', 'local');
    config()->set('envai.media.storage_prefix', 'media/v1/local');
    config()->set('envai.media.encryption_enabled', false);

    $this->keys = new InMemoryMediaKeyStore;
    app()->instance(MediaKeyStore::class, $this->keys);
});

function downloadArtifact(string $binary, bool $encrypted = false, ?DateTimeInterface $recordDeadline = null): array
{
    $record = $recordDeadline === null
        ? ImageGenerationRequestRecord::factory()->create()
        : ImageGenerationRequestRecord::factory()->expiringAt($recordDeadline)->create();

    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $record->getKey();
    $attempt->attempt_number = 1;
    $attempt->status = GenerationStatus::Processing;
    $attempt->save();

    if ($encrypted) {
        config()->set('envai.media.encryption_enabled', true);
        test()->keys->put(
            StagedUploadService::generationKeyId((string) $record->getKey()),
            random_bytes(32),
            $record->expires_at,
        );
    }

    $response = new ImageGenerationResponseData(
        model: 'test/model',
        provider: 'replicate',
        prompt: 'test',
        images: [
            new GeneratedImageData('asset-1', 'image/png', $binary, null, format: 'png'),
        ],
    );

    $files = app(ArtifactStorageService::class)->persistGeneratedImagesForAttempt(
        $attempt,
        $response,
        null,
        $recordDeadline ?? now()->addHour(),
    );

    $descriptor = array_filter([
        'artifact_id' => $files[0]->artifactId,
        'disk' => $files[0]->disk,
        'object_key' => $files[0]->objectKey,
        'mime_type' => $files[0]->mimeType,
        'size' => $files[0]->size,
        'envelope' => $files[0]->envelope,
        'wrapped_key' => $files[0]->wrappedKey,
        'download_url' => $files[0]->downloadUrl,
    ], fn ($value): bool => $value !== null);

    ImageGenerationRequestRecord::query()->findOrFail($record->getKey())->update([
        'result_files' => [$descriptor],
    ]);

    return [$record->fresh(), $files[0]];
}

describe('Artifact Download signed route', function (): void {
    it('serves the artifact with attachment, nosniff, csp and no-store headers', function (): void {
        $binary = '<svg xmlns="http://www.w3.org/2000/svg"><rect width="10" height="10"/></svg>';
        [, $file] = downloadArtifact($binary);

        $response = $this->get($file->downloadUrl);

        $response->assertSuccessful();
        $response->assertHeader('X-Content-Type-Options', 'nosniff');
        $response->assertHeader('Content-Security-Policy');
        expect($response->headers->get('Content-Disposition'))->toContain('attachment');
        expect($response->headers->get('Cache-Control'))->toContain('no-store');
        expect($response->content())->toBe($binary);
    });

    it('rejects unsigned requests with 403', function (): void {
        $response = $this->get('/api/v1/artifacts/download?generation=igr_01ARZ3NDEKTSV4RRFFQ69G5FAV&artifact=art_01ARZ3NDEKTSV4RRFFQ69G5FAV');

        $response->assertStatus(403);
    });

    it('rejects a tampered signature with 403', function (): void {
        $binary = 'artifact-bytes';
        [, $file] = downloadArtifact($binary);

        $response = $this->get($file->downloadUrl.'&signature=tampered');

        $response->assertStatus(403);
    });

    it('rejects a tampered artifact identifier with 403', function (): void {
        $binary = 'artifact-bytes';
        [, $file] = downloadArtifact($binary);

        $tampered = str_replace($file->artifactId, 'art_01ARZ3NDEKTSV4RRFFQ69G5FAV', $file->downloadUrl);

        $this->get($tampered)->assertStatus(403);
    });

    it('returns a generic 404 for a malformed generation identifier', function (): void {
        $url = URL::temporarySignedRoute('artifacts.download', now()->addHour(), [
            'generation' => 'not-a-generation',
            'artifact' => 'art_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        ], absolute: false);

        $response = $this->get($url);

        $response->assertNotFound();
        expect($response->json('error.message'))->toBe('Artifact not found.');
    });

    it('returns a generic 404 for an artifact that is not in the winning result files', function (): void {
        $binary = 'artifact-bytes';
        [$record, $file] = downloadArtifact($binary);

        $other = URL::temporarySignedRoute('artifacts.download', now()->addHour(), [
            'generation' => (string) $record->getKey(),
            'artifact' => 'art_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        ], absolute: false);

        $response = $this->get($other);

        $response->assertNotFound();
    });

    it('returns a generic 404 when the descriptor has no usable disk or object key', function (): void {
        $binary = 'artifact-bytes';
        [$record, $file] = downloadArtifact($binary);

        $descriptor = $record->result_files[0];
        $descriptor['disk'] = '';
        $record->update(['result_files' => [$descriptor]]);

        $this->get($file->downloadUrl)->assertNotFound();
    });

    it('returns a generic 404 for an expired signed url instead of a 403', function (): void {
        $url = URL::temporarySignedRoute('artifacts.download', now()->subMinute(), [
            'generation' => 'igr_01ARZ3NDEKTSV4RRFFQ69G5FAV',
            'artifact' => 'art_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        ], absolute: false);

        $response = $this->get($url);

        $response->assertNotFound();
        expect($response->json('error.message'))->toBe('Artifact not found.');
    });

    it('returns a generic 404 when the stored disk is not the configured disk', function (): void {
        $binary = 'artifact-bytes';
        [$record, $file] = downloadArtifact($binary);

        $descriptor = $record->result_files[0];
        $descriptor['disk'] = 'public';
        $record->update(['result_files' => [$descriptor]]);

        $this->get($file->downloadUrl)->assertNotFound();
    });

    it('returns a generic 404 when the stored object key is outside the managed prefix', function (): void {
        $binary = 'artifact-bytes';
        [$record, $file] = downloadArtifact($binary);

        $descriptor = $record->result_files[0];
        $descriptor['object_key'] = 'unmanaged/output.enc';
        $record->update(['result_files' => [$descriptor]]);

        $this->get($file->downloadUrl)->assertNotFound();
    });

    it('returns a generic 404 when encryption is enabled but the descriptor has no envelope', function (): void {
        $binary = 'artifact-bytes';
        [, $file] = downloadArtifact($binary);

        config()->set('envai.media.encryption_enabled', true);

        $this->get($file->downloadUrl)->assertNotFound();
    });

    it('returns a generic 404 when the configured disk resolver throws', function (): void {
        $binary = 'artifact-bytes';
        [, $file] = downloadArtifact($binary);

        config()->set('filesystems.default', 'undefined-disk');

        $this->get($file->downloadUrl)->assertNotFound();
    });

    it('returns a generic 404 when the stored object read returns a non-string', function (): void {
        $binary = 'artifact-bytes';
        [, $file] = downloadArtifact($binary);

        $mockDisk = Mockery::mock(Filesystem::class);
        $mockDisk->shouldReceive('get')->once()->andReturn(null);

        Storage::shouldReceive('disk')->with($file->disk)->andReturn($mockDisk);

        $this->get($file->downloadUrl)->assertNotFound();
    });

    it('returns a generic 404 when the stored result files are not an array', function (): void {
        $binary = 'artifact-bytes';
        [$record, $file] = downloadArtifact($binary);

        DB::table('image_generation_requests')
            ->where('id', (string) $record->getKey())
            ->update(['result_files' => null]);

        $this->get($file->downloadUrl)->assertNotFound();
    });

    it('returns a generic 404 once the generation deadline has passed', function (): void {
        $frozen = Carbon::parse('2026-10-20 10:00:00 UTC');
        Carbon::setTestNow($frozen);
        DB::statement("create or replace function public.clock_timestamp() returns timestamptz language sql immutable as \$body\$ select timestamptz '2026-10-20 10:00:00+00' \$body\$");
        DB::statement('set local search_path = public, pg_catalog');

        try {
            $binary = 'artifact-bytes';
            [$record, $file] = downloadArtifact($binary, recordDeadline: $frozen->copy()->addSecond());
            DB::statement("create or replace function public.clock_timestamp() returns timestamptz language sql immutable as \$body\$ select timestamptz '2026-10-20 10:00:02+00' \$body\$");

            $response = $this->get($file->downloadUrl);

            $response->assertNotFound();
            expect($response->json('error.message'))->toBe('Artifact not found.');
        } finally {
            Carbon::setTestNow();
        }
    });

    it('returns a generic 404 for a malformed artifact identifier', function (): void {
        $url = URL::temporarySignedRoute('artifacts.download', now()->addHour(), [
            'generation' => 'igr_01ARZ3NDEKTSV4RRFFQ69G5FAV',
            'artifact' => 'not-an-artifact',
        ], absolute: false);

        $response = $this->get($url);

        $response->assertNotFound();
        expect($response->json('error.message'))->toBe('Artifact not found.');
    });

    it('returns a generic 404 when the storage read throws', function (): void {
        $binary = 'artifact-bytes';
        [, $file] = downloadArtifact($binary);

        $mockDisk = Mockery::mock(Filesystem::class);
        $mockDisk->shouldReceive('get')->once()->andThrow(new RuntimeException('s3 read failed'));

        Storage::shouldReceive('disk')->with($file->disk)->andReturn($mockDisk);

        $this->get($file->downloadUrl)->assertNotFound();
    });

    it('returns a generic 404 when the stored object is missing', function (): void {
        $binary = 'artifact-bytes';
        [, $file] = downloadArtifact($binary);

        Storage::disk($file->disk)->delete($file->objectKey);

        $response = $this->get($file->downloadUrl);

        $response->assertNotFound();
    });

    it('returns a generic 404 when the generation disappears after the active check', function (): void {
        [$record, $file] = downloadArtifact('artifact-bytes');

        $deleted = false;

        DB::listen(function ($query) use (&$deleted, $record): void {
            if ($deleted) {
                return;
            }

            if (str_contains($query->sql, 'image_generation_requests') && str_contains($query->sql, 'expires_at')) {
                $deleted = true;
                DB::table('image_generation_requests')->where('id', $record->getKey())->delete();
            }
        });

        $this->get($file->downloadUrl)->assertNotFound();
    });

    it('returns a generic 404 when the generation disappears during the object read', function (): void {
        [$record, $file] = downloadArtifact('artifact-bytes');

        $disk = Mockery::mock(Filesystem::class);
        $disk->shouldReceive('get')->once()->andReturnUsing(function () use ($record): string {
            DB::table('image_generation_requests')->where('id', $record->getKey())->delete();

            return 'artifact-bytes';
        });

        Storage::shouldReceive('disk')->with($file->disk)->andReturn($disk);

        $this->get($file->downloadUrl)->assertNotFound();
    });

    it('returns a generic 404 when the ciphertext cannot be decrypted', function (): void {
        [, $file] = downloadArtifact('artifact-bytes', encrypted: true);

        Storage::disk($file->disk)->put($file->objectKey, 'not-a-valid-ciphertext');

        $this->get($file->downloadUrl)->assertNotFound();
    });

    it('returns a generic 404 when the generation disappears during decryption', function (): void {
        [$record, $file] = downloadArtifact('artifact-bytes', encrypted: true);

        $requestId = (string) $record->getKey();

        $keys = new class($requestId) extends InMemoryMediaKeyStore
        {
            public function __construct(private readonly string $requestId) {}

            public function get(string $keyId): string
            {
                DB::table('image_generation_requests')->where('id', $this->requestId)->delete();

                return parent::get($keyId);
            }
        };

        app()->instance(MediaKeyStore::class, $keys);
        $keys->put(StagedUploadService::generationKeyId($requestId), random_bytes(32), $record->expires_at);

        $this->get($file->downloadUrl)->assertNotFound();
    });
});

describe('Artifact Download encryption', function (): void {
    it('stores ciphertext and serves the decrypted artifact only through the live signed url', function (): void {
        $binary = '<svg xmlns="http://www.w3.org/2000/svg"><circle r="5"/></svg>';
        [, $file] = downloadArtifact($binary, encrypted: true);

        expect(Storage::disk($file->disk)->get($file->objectKey))->not->toBe($binary);
        expect($file->envelope)->toBeArray();
        expect($file->wrappedKey)->toBeString();

        $response = $this->get($file->downloadUrl);

        $response->assertSuccessful();
        expect($response->content())->toBe($binary);
    });

    it('returns a generic 404 when the generation key is unavailable', function (): void {
        $binary = 'artifact-bytes';
        [$record, $file] = downloadArtifact($binary, encrypted: true);

        $this->keys->delete(StagedUploadService::generationKeyId((string) $record->getKey()));

        $response = $this->get($file->downloadUrl);

        $response->assertNotFound();
        expect($response->json('error.message'))->toBe('Artifact not found.');
    });
});
