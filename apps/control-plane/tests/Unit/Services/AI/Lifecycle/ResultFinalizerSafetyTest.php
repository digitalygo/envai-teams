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
use Illuminate\Contracts\Events\Dispatcher;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\Storage;

beforeEach(function (): void {
    Storage::fake('public');
    Storage::fake('local');
    Carbon::setTestNow();

    $this->makeRequest = function (): ImageGenerationRequestRecord {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'test/model';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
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

    ImageGenerationRequestRecord::updating(function (): void {
        throw new RuntimeException('db unavailable');
    });

    expect(fn () => app(ResultFinalizer::class)->finalize($record, ($this->makeUpdate)()))
        ->toThrow(RuntimeException::class, 'db unavailable');

    expect(Storage::disk('public')->allFiles())->toBe([]);
    expect($record->fresh()->status)->toBe(GenerationStatus::Processing);
});

it('deletes stored attempt artifacts and preserves the db exception when the attempt transaction fails', function (): void {
    $record = ($this->makeRequest)();
    $attempt = ($this->makeAttempt)($record);

    ImageGenerationAttemptRecord::updating(function (): void {
        throw new RuntimeException('attempt db unavailable');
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
    );

    expect(fn () => $finalizer->finalize($record, ($this->makeUpdate)()))
        ->toThrow(RuntimeException::class, 'listener failed');

    expect(Storage::disk('public')->allFiles())->not->toBe([]);
    expect($record->fresh()->status)->toBe(GenerationStatus::Succeeded);
});

it('captures completion time after the lock guard and aligns the signed expiry', function (): void {
    Carbon::setTestNow('2026-09-11 12:00:00');

    $record = ($this->makeRequest)();
    $lockedAt = Carbon::parse('2026-09-11 12:05:00')->timestamp;

    ImageGenerationRequestRecord::retrieved(function (): void {
        if (Carbon::now()->timestamp === Carbon::parse('2026-09-11 12:00:00')->timestamp) {
            Carbon::setTestNow('2026-09-11 12:05:00');
        }
    });

    $result = app(ResultFinalizer::class)->finalize($record, ($this->makeUpdate)());

    expect($result->completed_at->timestamp)->toBe($lockedAt);
    expect($result->expires_at->timestamp)->toBe($lockedAt + 86400);

    parse_str((string) parse_url($result->result_files[0]['download_url'], PHP_URL_QUERY), $query);
    expect((int) $query['expires'])->toBe($lockedAt + 86400);
});
