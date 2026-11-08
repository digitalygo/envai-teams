<?php

declare(strict_types=1);

use App\Events\AI\ImageGenerationFinalized;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationDeliveryEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Base\AbstractModelDriver;
use App\Services\AI\Base\AbstractProviderDriver;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Internal\ProviderSubmissionResultData;
use App\Services\AI\Data\Internal\ProviderWebhookEnvelopeData;
use App\Services\AI\Data\Responses\GeneratedImageData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\NormalizedFailureData;
use App\Services\AI\Enums\ClientWebhookDeliveryStatus;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Exceptions\ProviderTransportException;
use App\Services\AI\Helpers\BinaryImageConverter;
use App\Services\AI\Helpers\ImageFormatConverter;
use App\Services\AI\Lifecycle\ArtifactStorageService;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use App\Services\AI\ProviderRegistry;
use Illuminate\Http\Client\Factory;
use Illuminate\Http\Client\PendingRequest;
use Illuminate\Http\Request;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Storage;

describe('ResultFinalizer', function (): void {
    beforeEach(function (): void {
        Carbon::setTestNow(Carbon::now()->startOfSecond());
        Event::fake();
        Storage::fake('public');
        config()->set('filesystems.default', 'public');
        Http::fake();

        $this->providerDriver = new class(app(Factory::class)) extends AbstractProviderDriver
        {
            public ?string $shouldDownload = null;

            public ?string $shouldRejectDownloadWith = null;

            public function key(): string
            {
                return 'replicate';
            }

            public function models(): array
            {
                return [];
            }

            public function submit(
                ImageGenerationRequestRecord $record,
                AbstractModelDriver $modelDriver,
                array $payload,
            ): ProviderSubmissionResultData {
                return new ProviderSubmissionResultData('p-1', 'j-1', GenerationStatus::Submitted, []);
            }

            public function verifyWebhook(Request $request): void {}

            public function parseWebhook(Request $request): ProviderWebhookEnvelopeData
            {
                return new ProviderWebhookEnvelopeData(null, null, null, null, []);
            }

            public function poll(ImageGenerationRequestRecord $record): ProviderWebhookEnvelopeData
            {
                return new ProviderWebhookEnvelopeData(null, null, null, null, []);
            }

            public function downloadOutput(string $url): string
            {
                if ($this->shouldRejectDownloadWith !== null) {
                    throw new ProviderTransportException($this->shouldRejectDownloadWith);
                }

                return $this->shouldDownload ?? parent::downloadOutput($url);
            }

            protected function pendingRequest(): PendingRequest
            {
                return Http::acceptJson()->asJson()->timeout(60);
            }
        };

        $registry = new ProviderRegistry([$this->providerDriver]);
        $registry->boot();

        app()->instance(ProviderRegistry::class, $registry);
        $binaryImageConverter = new BinaryImageConverter(new ImageFormatConverter);
        app()->instance(ArtifactStorageService::class, app(ArtifactStorageService::class));

        $this->finalizer = app(ResultFinalizer::class);
    });

    afterEach(function (): void {
        Carbon::setTestNow();
    });

    it('sets completed_at and result_payload on terminal succeeded update', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $update = new LifecycleUpdateData(
            status: GenerationStatus::Succeeded,
            response: new ImageGenerationResponseData(
                model: 'test/model',
                provider: 'replicate',
                prompt: 'test prompt',
                images: [
                    new GeneratedImageData(
                        providerAssetId: 'asset-1',
                        mimeType: 'image/jpeg',
                        binaryPayload: 'fake-binary-data',
                        sourceUrl: null,
                        format: 'jpeg',
                    ),
                ],
            ),
        );

        $result = $this->finalizer->finalize($record, $update);

        expect($result->status)->toBe(GenerationStatus::Succeeded);
        expect($result->completed_at)->not->toBeNull();
        expect($result->result_payload)->not->toBeNull();
        expect($result->result_payload['model'])->toBe('test/model');
        expect($result->result_files)->not->toBeNull();
        expect($result->next_poll_at)->toBeNull();

        Event::assertDispatched(ImageGenerationFinalized::class);
    });

    it('downloaded remote URL is stored locally and source_url updated to the signed download URL', function (): void {
        $this->providerDriver->shouldDownload = 'downloaded-image-bytes';

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $update = new LifecycleUpdateData(
            status: GenerationStatus::Succeeded,
            response: new ImageGenerationResponseData(
                model: 'test/model',
                provider: 'replicate',
                prompt: 'test prompt',
                images: [
                    new GeneratedImageData(
                        providerAssetId: 'asset-1',
                        mimeType: 'image/jpeg',
                        binaryPayload: null,
                        sourceUrl: 'https://replicate.delivery/output.jpg',
                        format: 'jpeg',
                    ),
                ],
            ),
        );

        $result = $this->finalizer->finalize($record, $update);

        expect($result->status)->toBe(GenerationStatus::Succeeded);
        expect($result->result_payload['images'][0]['source_url'])
            ->not->toBe('https://replicate.delivery/output.jpg');
        expect($result->result_files)->toHaveCount(1);
        expect($result->result_files[0]['disk'])->not->toBe('remote');
        expect($result->result_files[0]['disk'])->toBe('public');
        expect($result->result_files[0]['object_key'])->toContain((string) $record->getKey());
        expect($result->result_files[0])->not->toHaveKey('public_url');
        expect($result->result_files[0]['download_url'])->not->toBeNull();
        expect($result->result_files[0]['download_url'])->toContain('artifacts/download');
        expect($result->result_files[0]['download_url'])->toContain('signature=');
        expect($result->result_payload['images'][0]['source_url'])->toBe($result->result_files[0]['download_url']);

        Storage::disk('public')->assertExists($result->result_files[0]['object_key']);
    });

    it('keeps the immutable admission deadline when artifacts are persisted', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $update = new LifecycleUpdateData(
            status: GenerationStatus::Succeeded,
            response: new ImageGenerationResponseData(
                model: 'test/model',
                provider: 'replicate',
                prompt: 'test prompt',
                images: [
                    new GeneratedImageData(
                        providerAssetId: 'asset-1',
                        mimeType: 'image/png',
                        binaryPayload: 'binary-content',
                        sourceUrl: null,
                        format: 'png',
                    ),
                ],
            ),
        );

        $result = $this->finalizer->finalize($record, $update);

        expect($result->expires_at)->not->toBeNull();

        expect($result->expires_at->equalTo($record->expires_at))->toBeTrue();
    });

    it('sets completed_at and error_payload on terminal failed update', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $update = new LifecycleUpdateData(
            status: GenerationStatus::Failed,
            failure: new NormalizedFailureData(
                code: 'provider_error',
                message: 'Something went wrong',
                meta: ['detail' => 'NSFW content'],
            ),
        );

        $result = $this->finalizer->finalize($record, $update);

        expect($result->status)->toBe(GenerationStatus::Failed);
        expect($result->completed_at)->not->toBeNull();
        expect($result->error_payload)->not->toBeNull();
        expect($result->error_payload['code'])->toBe('provider_error');
        expect($result->error_payload['message'])->toBe('Something went wrong');
        expect($result->result_payload)->toBeNull();
        expect($result->next_poll_at)->toBeNull();

        Event::assertDispatched(ImageGenerationFinalized::class);
    });

    it('skips finalization when status is already terminal', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->status = GenerationStatus::Succeeded;
        $record->completed_at = now();
        $record->result_payload = ['model' => 'test/model'];
        assignGenerationDeadline($record);
        $record->save();

        $update = new LifecycleUpdateData(
            status: GenerationStatus::Succeeded,
            response: new ImageGenerationResponseData(
                model: 'test/model',
                provider: 'replicate',
                prompt: 'other prompt',
                images: [],
            ),
        );

        $result = $this->finalizer->finalize($record, $update);

        expect($result->result_payload['model'])->toBe('test/model');
        expect($result->result_payload)->not->toHaveKey('prompt');

        Event::assertNotDispatched(ImageGenerationFinalized::class);
    });

    it('skips finalization for non-terminal status', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->status = GenerationStatus::Processing;
        assignGenerationDeadline($record);
        $record->save();

        $update = new LifecycleUpdateData(status: GenerationStatus::Processing);

        $result = $this->finalizer->finalize($record, $update);

        expect($result->completed_at)->toBeNull();

        Event::assertNotDispatched(ImageGenerationFinalized::class);
    });

    it('does not overwrite or redispatch when record is already terminal in database', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        ImageGenerationRequestRecord::query()
            ->whereKey($record->getKey())
            ->update([
                'status' => 'succeeded',
                'completed_at' => now(),
                'result_payload' => json_encode(['model' => 'test/model', 'images' => [['source_url' => 'https://original.example.com/img.jpg']]]),
            ]);

        $update = new LifecycleUpdateData(
            status: GenerationStatus::Failed,
            failure: new NormalizedFailureData(
                code: 'late_arrival',
                message: 'Late failure must not overwrite',
                meta: [],
            ),
        );

        $result = $this->finalizer->finalize($record, $update);

        expect($result->status)->toBe(GenerationStatus::Succeeded);
        expect($result->error_payload)->toBeNull();
        expect($result->result_payload['images'][0]['source_url'])->toBe('https://original.example.com/img.jpg');

        Event::assertNotDispatched(ImageGenerationFinalized::class);
    });

    it('completes full lifecycle: transition then finalize for terminal succeeded', function (): void {
        $transitionService = app(StateTransitionService::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $update = new LifecycleUpdateData(
            status: GenerationStatus::Succeeded,
            response: new ImageGenerationResponseData(
                model: 'test/model',
                provider: 'replicate',
                prompt: 'test prompt',
                images: [
                    new GeneratedImageData(
                        providerAssetId: 'asset-1',
                        mimeType: 'image/jpeg',
                        binaryPayload: 'binary-sample',
                        sourceUrl: null,
                        format: 'jpeg',
                    ),
                ],
            ),
        );

        $record = $transitionService->applyLifecycleUpdate($record, $update, 'webhook');

        expect($record->status)->toBe(GenerationStatus::Processing);
        expect($record->last_webhook_at)->not->toBeNull();
        expect($record->completed_at)->toBeNull();

        $record = $this->finalizer->finalize($record, $update);

        expect($record->status)->toBe(GenerationStatus::Succeeded);
        expect($record->completed_at)->not->toBeNull();
        expect($record->result_payload)->not->toBeNull();
        expect($record->result_payload['model'])->toBe('test/model');
        expect($record->result_files)->not->toBeNull();

        Event::assertDispatched(ImageGenerationFinalized::class);
    });

    it('download rejects non-image Content-Type', function (): void {
        $this->providerDriver->shouldRejectDownloadWith = 'Unacceptable Content-Type for artifact download: text/plain';

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $update = new LifecycleUpdateData(
            status: GenerationStatus::Succeeded,
            response: new ImageGenerationResponseData(
                model: 'test/model',
                provider: 'replicate',
                prompt: 'test prompt',
                images: [
                    new GeneratedImageData(
                        providerAssetId: 'asset-1',
                        mimeType: 'image/jpeg',
                        binaryPayload: null,
                        sourceUrl: 'https://replicate.delivery/output.txt',
                        format: 'jpeg',
                    ),
                ],
            ),
        );

        expect(fn () => $this->finalizer->finalize($record, $update))
            ->toThrow(ProviderTransportException::class, 'Unacceptable Content-Type');
    });

    it('download rejects empty body', function (): void {
        $this->providerDriver->shouldRejectDownloadWith = 'Downloaded artifact body is empty';

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $update = new LifecycleUpdateData(
            status: GenerationStatus::Succeeded,
            response: new ImageGenerationResponseData(
                model: 'test/model',
                provider: 'replicate',
                prompt: 'test prompt',
                images: [
                    new GeneratedImageData(
                        providerAssetId: 'asset-1',
                        mimeType: 'image/png',
                        binaryPayload: null,
                        sourceUrl: 'https://replicate.delivery/empty.jpg',
                        format: 'png',
                    ),
                ],
            ),
        );

        expect(fn () => $this->finalizer->finalize($record, $update))
            ->toThrow(ProviderTransportException::class);
    });

    it('converts binary payload from png to webp when target format is webp', function (): void {
        $pngImage = imagecreatetruecolor(1, 1);
        imagefill($pngImage, 0, 0, imagecolorallocate($pngImage, 255, 255, 255));
        ob_start();
        imagepng($pngImage);
        $pngBinary = ob_get_clean();
        imagedestroy($pngImage);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $record->request_payload = ['format' => 'webp', 'prompt' => 'test'];
        $record->expires_at = now()->addHours(2);
        $record->save();

        $update = new LifecycleUpdateData(
            status: GenerationStatus::Succeeded,
            response: new ImageGenerationResponseData(
                model: 'test/model',
                provider: 'replicate',
                prompt: 'test prompt',
                images: [
                    new GeneratedImageData(
                        providerAssetId: 'asset-1',
                        mimeType: 'image/png',
                        binaryPayload: $pngBinary,
                        sourceUrl: null,
                        format: 'png',
                    ),
                ],
            ),
        );

        $result = $this->finalizer->finalize($record, $update);

        expect($result->status)->toBe(GenerationStatus::Succeeded);
        expect($result->result_payload['format'])->toBe('webp');
        expect($result->result_payload['images'][0]['format'])->toBe('webp');
        expect($result->result_payload['images'][0]['mime_type'])->toBe('image/webp');
        expect($result->result_files[0]['mime_type'])->toBe('image/webp');
        expect(str_ends_with($result->result_files[0]['object_key'], '.enc'))->toBeTrue();

        Storage::disk('public')->assertExists($result->result_files[0]['object_key']);
        $stored = Storage::disk('public')->get($result->result_files[0]['object_key']);
        expect(strlen($stored))->toBeGreaterThan(0);

        $converter = new ImageFormatConverter;
        $roundTrip = $converter->convert($stored, 'webp', 'png');
        expect(strlen($roundTrip))->toBeGreaterThan(0);
    });

    it('preserves png binary when target format matches source', function (): void {
        $pngImage = imagecreatetruecolor(1, 1);
        imagefill($pngImage, 0, 0, imagecolorallocate($pngImage, 255, 255, 255));
        ob_start();
        imagepng($pngImage);
        $pngBinary = ob_get_clean();
        imagedestroy($pngImage);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $record->request_payload = ['format' => 'png', 'prompt' => 'test'];
        $record->expires_at = now()->addHours(2);
        $record->save();

        $update = new LifecycleUpdateData(
            status: GenerationStatus::Succeeded,
            response: new ImageGenerationResponseData(
                model: 'test/model',
                provider: 'replicate',
                prompt: 'test prompt',
                images: [
                    new GeneratedImageData(
                        providerAssetId: 'asset-1',
                        mimeType: 'image/png',
                        binaryPayload: $pngBinary,
                        sourceUrl: null,
                        format: 'png',
                    ),
                ],
            ),
        );

        $result = $this->finalizer->finalize($record, $update);

        expect($result->status)->toBe(GenerationStatus::Succeeded);
        expect($result->result_payload['format'])->toBe('png');
        expect($result->result_payload['images'][0]['format'])->toBe('png');
        expect($result->result_payload['images'][0]['mime_type'])->toBe('image/png');
        expect($result->result_files[0]['mime_type'])->toBe('image/png');
        expect(str_ends_with($result->result_files[0]['object_key'], '.enc'))->toBeTrue();

        Storage::disk('public')->assertExists($result->result_files[0]['object_key']);
        expect(Storage::disk('public')->get($result->result_files[0]['object_key']))->toBe($pngBinary);
    });

    it('leaves format unchanged when request_payload has no format', function (): void {
        $pngImage = imagecreatetruecolor(1, 1);
        imagefill($pngImage, 0, 0, imagecolorallocate($pngImage, 255, 255, 255));
        ob_start();
        imagepng($pngImage);
        $pngBinary = ob_get_clean();
        imagedestroy($pngImage);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $record->request_payload = ['prompt' => 'test'];
        $record->expires_at = now()->addHours(2);
        $record->save();

        $update = new LifecycleUpdateData(
            status: GenerationStatus::Succeeded,
            response: new ImageGenerationResponseData(
                model: 'test/model',
                provider: 'replicate',
                prompt: 'test prompt',
                images: [
                    new GeneratedImageData(
                        providerAssetId: 'asset-1',
                        mimeType: 'image/jpeg',
                        binaryPayload: $pngBinary,
                        sourceUrl: null,
                        format: 'jpeg',
                    ),
                ],
            ),
        );

        $result = $this->finalizer->finalize($record, $update);

        expect($result->status)->toBe(GenerationStatus::Succeeded);
        expect($result->result_payload['format'])->toBe('png');
        expect($result->result_payload['images'][0]['format'])->toBe('png');
        expect($result->result_files[0]['mime_type'])->toBe('image/png');
        expect(str_ends_with($result->result_files[0]['object_key'], '.enc'))->toBeTrue();
    });

    it('converts downloaded png to webp when target format is webp', function (): void {
        $pngImage = imagecreatetruecolor(1, 1);
        imagefill($pngImage, 0, 0, imagecolorallocate($pngImage, 255, 255, 255));
        ob_start();
        imagepng($pngImage);
        $pngBinary = ob_get_clean();
        imagedestroy($pngImage);

        $this->providerDriver->shouldDownload = $pngBinary;

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $record->request_payload = ['format' => 'webp', 'prompt' => 'test'];
        $record->expires_at = now()->addHours(2);
        $record->save();

        $update = new LifecycleUpdateData(
            status: GenerationStatus::Succeeded,
            response: new ImageGenerationResponseData(
                model: 'test/model',
                provider: 'replicate',
                prompt: 'test prompt',
                images: [
                    new GeneratedImageData(
                        providerAssetId: 'asset-1',
                        mimeType: 'image/png',
                        binaryPayload: null,
                        sourceUrl: 'https://replicate.delivery/output.png',
                        format: 'png',
                    ),
                ],
            ),
        );

        $result = $this->finalizer->finalize($record, $update);

        expect($result->status)->toBe(GenerationStatus::Succeeded);
        expect($result->result_payload['format'])->toBe('webp');
        expect($result->result_payload['images'][0]['format'])->toBe('webp');
        expect($result->result_payload['images'][0]['mime_type'])->toBe('image/webp');
        expect($result->result_files[0]['mime_type'])->toBe('image/webp');
        expect(str_ends_with($result->result_files[0]['object_key'], '.enc'))->toBeTrue();

        Storage::disk('public')->assertExists($result->result_files[0]['object_key']);
    });

    it('does not finalize or dispatch when artifact storage fails', function (): void {
        config()->set('filesystems.default', 'missing-artifact-disk');

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $update = new LifecycleUpdateData(
            status: GenerationStatus::Succeeded,
            response: new ImageGenerationResponseData(
                model: 'test/model',
                provider: 'replicate',
                prompt: 'test prompt',
                images: [
                    new GeneratedImageData(
                        providerAssetId: 'asset-1',
                        mimeType: 'image/png',
                        binaryPayload: 'binary-content',
                        sourceUrl: null,
                        format: 'png',
                    ),
                ],
            ),
        );

        expect(fn () => $this->finalizer->finalize($record, $update))
            ->toThrow(RuntimeException::class, 'not defined');

        $record->refresh();

        expect($record->status)->toBe(GenerationStatus::Processing);
        expect($record->completed_at)->toBeNull();
        expect($record->result_payload)->toBeNull();
        expect($record->result_files)->toBeNull();

        Event::assertNotDispatched(ImageGenerationFinalized::class);
    });

    it('aligns signed download expiry with the attempt completion window', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $attempt = new ImageGenerationAttemptRecord;
        $attempt->request_id = $record->getKey();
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

        $record->current_attempt_id = $attempt->getKey();
        $record->save();

        $update = new LifecycleUpdateData(
            status: GenerationStatus::Succeeded,
            response: new ImageGenerationResponseData(
                model: 'test/model',
                provider: 'replicate',
                prompt: 'test prompt',
                images: [
                    new GeneratedImageData(
                        providerAssetId: 'asset-1',
                        mimeType: 'image/png',
                        binaryPayload: 'binary-content',
                        sourceUrl: null,
                        format: 'png',
                    ),
                ],
            ),
        );

        $attempt = $this->finalizer->finalizeAttempt($attempt, $update);
        $record = $this->finalizer->finalizeRequestFromAttempt($record, $attempt);

        expect($attempt->completed_at)->not->toBeNull();
        expect($record->expires_at)->not->toBeNull();

        $expected = $record->expires_at;
        expect($record->expires_at->timestamp)->toBe($expected->timestamp);

        parse_str((string) parse_url($attempt->result_files[0]['download_url'], PHP_URL_QUERY), $query);
        expect((int) $query['expires'])->toBe($expected->timestamp);
    });

    it('persists a content-free delivery obligation with the terminal publication', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Processing;
        $record->webhook_url = 'https://example.com/webhook';
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $attempt = new ImageGenerationAttemptRecord;
        $attempt->request_id = $record->getKey();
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

        $record->current_attempt_id = $attempt->getKey();
        $record->save();

        $update = new LifecycleUpdateData(
            status: GenerationStatus::Succeeded,
            response: new ImageGenerationResponseData(
                model: 'test/model',
                provider: 'replicate',
                prompt: 'test prompt',
                images: [
                    new GeneratedImageData(
                        providerAssetId: 'asset-1',
                        mimeType: 'image/png',
                        binaryPayload: 'binary-content',
                        sourceUrl: null,
                        format: 'png',
                    ),
                ],
            ),
        );

        $attempt = $this->finalizer->finalizeAttempt($attempt, $update);
        $record = $this->finalizer->finalizeRequestFromAttempt($record, $attempt);

        $delivery = ImageGenerationDeliveryEvent::query()
            ->where('request_id', (string) $record->getKey())
            ->first();

        expect($delivery)->not->toBeNull();
        expect($delivery->event_name)->toBe('image_generation_finalized');
        expect($delivery->status)->toBe(ClientWebhookDeliveryStatus::Pending);
        expect($delivery->payload)->toBe([]);
    });

    it('does not extend a shorter admission deadline at completion', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        assignGenerationDeadline($record, now()->addMinutes(30));
        $record->save();

        $deadline = $record->expires_at->timestamp;

        $update = new LifecycleUpdateData(
            status: GenerationStatus::Succeeded,
            response: new ImageGenerationResponseData(
                model: 'test/model',
                provider: 'replicate',
                prompt: 'test prompt',
                images: [
                    new GeneratedImageData(
                        providerAssetId: 'asset-1',
                        mimeType: 'image/png',
                        binaryPayload: 'binary-content',
                        sourceUrl: null,
                        format: 'png',
                    ),
                ],
            ),
        );

        $result = $this->finalizer->finalize($record, $update);

        expect($result->status)->toBe(GenerationStatus::Succeeded);
        expect($result->expires_at->timestamp)->toBe($deadline);
    });

    it('does not finalize or dispatch when the admission deadline has passed', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        assignGenerationDeadline($record, now()->subSecond());
        $record->save();

        $update = new LifecycleUpdateData(
            status: GenerationStatus::Succeeded,
            response: new ImageGenerationResponseData(
                model: 'test/model',
                provider: 'replicate',
                prompt: 'test prompt',
                images: [
                    new GeneratedImageData(
                        providerAssetId: 'asset-1',
                        mimeType: 'image/png',
                        binaryPayload: 'binary-content',
                        sourceUrl: null,
                        format: 'png',
                    ),
                ],
            ),
        );

        $result = $this->finalizer->finalize($record, $update);

        expect($result->status)->toBe(GenerationStatus::Processing);
        expect($result->result_payload)->toBeNull();
        Event::assertNotDispatched(ImageGenerationFinalized::class);
    });

    it('aligns signed download expiry with the legacy completion window', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $record->expires_at = now()->addHours(2);
        $record->save();

        $update = new LifecycleUpdateData(
            status: GenerationStatus::Succeeded,
            response: new ImageGenerationResponseData(
                model: 'test/model',
                provider: 'replicate',
                prompt: 'test prompt',
                images: [
                    new GeneratedImageData(
                        providerAssetId: 'asset-1',
                        mimeType: 'image/png',
                        binaryPayload: 'binary-content',
                        sourceUrl: null,
                        format: 'png',
                    ),
                ],
            ),
        );

        $result = $this->finalizer->finalize($record, $update);

        expect($result->completed_at)->not->toBeNull();
        expect($result->expires_at)->not->toBeNull();

        $expected = $result->expires_at;
        expect($result->expires_at->timestamp)->toBe($expected->timestamp);

        parse_str((string) parse_url($result->result_files[0]['download_url'], PHP_URL_QUERY), $query);
        expect((int) $query['expires'])->toBe($expected->timestamp);
    });
});
