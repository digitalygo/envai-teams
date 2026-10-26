<?php

declare(strict_types=1);

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Responses\GeneratedImageData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Helpers\BinaryImageConverter;
use App\Services\AI\Helpers\ImageFormatConverter;
use App\Services\AI\Lifecycle\ArtifactStorageService;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\Media\MediaClock;
use Illuminate\Contracts\Events\Dispatcher;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\Facades\Storage;

beforeEach(function (): void {
    Storage::fake('public');
    Storage::fake('local');
    Event::fake();
    config()->set('filesystems.default', 'public');
    Carbon::setTestNow();

    $this->makeRequest = function (?Carbon $expiresAt = null): ImageGenerationRequestRecord {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        assignGenerationDeadline($record, $expiresAt);
        $record->save();

        return $record;
    };

    $this->makeAttempt = function (ImageGenerationRequestRecord $record): ImageGenerationAttemptRecord {
        $attempt = new ImageGenerationAttemptRecord;
        $attempt->request_id = (string) $record->getKey();
        $attempt->attempt_number = 1;
        $attempt->provider = 'replicate';
        $attempt->model = 'test/model';
        $attempt->canonical_model = 'test/model';
        $attempt->provider_driver = 'replicate';
        $attempt->model_driver = 'test/model';
        $attempt->status = GenerationStatus::Processing;
        $attempt->request_payload = ['format' => 'png'];
        $attempt->submitted_at = now();
        $attempt->save();

        return $attempt;
    };

    $this->makeUpdate = fn (): LifecycleUpdateData => new LifecycleUpdateData(
        status: GenerationStatus::Succeeded,
        response: new ImageGenerationResponseData(
            model: 'test/model',
            provider: 'replicate',
            prompt: 'test prompt',
            images: [
                new GeneratedImageData(
                    providerAssetId: 'asset-1',
                    mimeType: 'image/png',
                    binaryPayload: base64_decode(validPngBase64()),
                    sourceUrl: null,
                    format: 'png',
                ),
            ],
        ),
    );
});

afterEach(function (): void {
    ImageGenerationRequestRecord::flushEventListeners();
    ImageGenerationAttemptRecord::flushEventListeners();
    Carbon::setTestNow();
});

it('deletes stored artifacts and preserves the db exception when the legacy transaction fails', function (): void {
    $record = ($this->makeRequest)();

    $databaseUpdateFailed = false;
    DB::beforeExecuting(function (string $query) use (&$databaseUpdateFailed): void {
        if (! $databaseUpdateFailed && str_contains(mb_strtolower($query), 'update "image_generation_requests"')) {
            $databaseUpdateFailed = true;
            throw new RuntimeException('db unavailable');
        }
    });

    expect(fn () => app(ResultFinalizer::class)->finalize($record, ($this->makeUpdate)()))
        ->toThrow(RuntimeException::class, 'db unavailable');

    expect(Storage::disk('public')->allFiles())->toBe([]);
    expect($record->fresh()->status)->toBe(GenerationStatus::Processing);
});

it('deletes stored attempt artifacts and preserves the db exception when the attempt transaction fails', function (): void {
    $record = ($this->makeRequest)();
    $attempt = ($this->makeAttempt)($record);

    $databaseUpdateFailed = false;
    DB::beforeExecuting(function (string $query) use (&$databaseUpdateFailed): void {
        if (! $databaseUpdateFailed && str_contains(mb_strtolower($query), 'update "image_generation_attempts"')) {
            $databaseUpdateFailed = true;
            throw new RuntimeException('attempt db unavailable');
        }
    });

    expect(fn () => app(ResultFinalizer::class)->finalizeAttempt($attempt, ($this->makeUpdate)()))
        ->toThrow(RuntimeException::class, 'attempt db unavailable');

    expect(Storage::disk('public')->allFiles())->toBe([]);
    expect($attempt->fresh()->status)->toBe(GenerationStatus::Processing);
});

it('does not delete stored artifacts when event dispatch fails after a successful commit', function (): void {
    $record = ($this->makeRequest)();

    $events = Mockery::mock(Dispatcher::class);
    $events->shouldReceive('dispatch')->once()->andThrow(new RuntimeException('listener failed'));

    $finalizer = new ResultFinalizer(
        app(ArtifactStorageService::class),
        $events,
        new BinaryImageConverter(new ImageFormatConverter),
        new MediaClock,
    );

    expect(fn () => $finalizer->finalize($record, ($this->makeUpdate)()))
        ->toThrow(RuntimeException::class, 'listener failed');

    expect(Storage::disk('public')->allFiles())->not->toBe([]);
    expect($record->fresh()->status)->toBe(GenerationStatus::Succeeded);
});

it('does not publish a terminal attempt once the db clock reaches the parent deadline', function (): void {
    $record = ($this->makeRequest)(app(MediaClock::class)->now());
    $attempt = ($this->makeAttempt)($record);

    $attempt = app(ResultFinalizer::class)->finalizeAttempt($attempt, ($this->makeUpdate)());

    expect($attempt->fresh()->status)->toBe(GenerationStatus::Processing);
    expect(Storage::disk('public')->allFiles())->toBe([]);
});

it('captures completion time after the lock guard and aligns the signed expiry', function (): void {
    $record = ($this->makeRequest)();

    $before = app(MediaClock::class)->now();

    $result = app(ResultFinalizer::class)->finalize($record, ($this->makeUpdate)());

    $after = app(MediaClock::class)->now();

    expect($result->completed_at)->not->toBeNull();
    expect($result->completed_at->timestamp)->toBeGreaterThanOrEqual($before->timestamp);
    expect($result->completed_at->timestamp)->toBeLessThanOrEqual($after->timestamp);
    expect($result->expires_at)->not->toBeNull();

    $deadline = $result->expires_at->timestamp;

    parse_str((string) parse_url($result->result_files[0]['download_url'], PHP_URL_QUERY), $query);
    expect((int) $query['expires'])->toBe($deadline);
});
