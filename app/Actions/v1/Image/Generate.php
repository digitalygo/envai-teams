<?php

declare(strict_types=1);

namespace App\Actions\v1\Image;

use App\Http\Requests\v1\Image\GenerateRequest;
use App\Http\Resources\v1\Image\ImageGenerationAcceptedResource;
use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Requests\ImageDimensionsData;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Requests\InputImageData;
use App\Services\AI\Data\Responses\NormalizedFailureData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Enums\InputImageType;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use App\Services\AI\ProviderDispatcher;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;
use Illuminate\Validation\ValidationException;
use Lorisleiva\Actions\Concerns\AsAction;

final class Generate
{
    use AsAction;

    private const int MAX_UPLOAD_AGGREGATE_BYTES = 50 * 1024 * 1024;

    public function __construct(
        private readonly ProviderDispatcher $providerDispatcher,
        private readonly StateTransitionService $stateTransitionService,
        private readonly ResultFinalizer $resultFinalizer,
    ) {}

    /**
     * @param  array<string, mixed>  $requestPayload
     */
    public function handle(ImageGenerationRequestData $data, array $requestPayload): ImageGenerationRequestRecord
    {
        $pair = $this->providerDispatcher->resolve($data->model);

        $normalized = $pair->modelDriver->normalizeRequest($data);
        $payload = $pair->modelDriver->buildProviderPayload($normalized);

        $record = new ImageGenerationRequestRecord;
        $record->model = $data->model;
        $record->webhook_url = $data->webhookUrl;
        $record->callback_token = (string) Str::uuid();
        $record->request_payload = $requestPayload;
        $record->status = GenerationStatus::Accepted;
        $record->provider = $pair->providerDriver->key();
        $record->provider_driver = $pair->providerDriver::class;
        $record->model_driver = $pair->modelDriver::class;
        $record->effective_payload = $normalized->toArray();
        $record->save();

        $submission = $pair->providerDriver->submit($record, $pair->modelDriver, $payload);

        if ($submission->status === GenerationStatus::Succeeded) {
            $rawResponse = $submission->meta['raw_response'] ?? null;
            if (is_array($rawResponse)) {
                $lifecycle = $pair->modelDriver->interpretLifecyclePayload($rawResponse, $record);
                $record = $this->resultFinalizer->finalize($record, $lifecycle);
                $record->update([
                    'provider_request_id' => $submission->providerRequestId,
                    'provider_job_id' => $submission->providerJobId,
                    'submitted_at' => now(),
                ]);
                $record->refresh();
            }

            return $record;
        }

        if ($submission->status === GenerationStatus::Failed) {
            $lifecycle = new LifecycleUpdateData(
                status: GenerationStatus::Failed,
                failure: new NormalizedFailureData(
                    code: $submission->meta['failure_code'] ?? 'vertex_failure',
                    message: $submission->meta['failure_message'] ?? 'Vertex generation failed.',
                    meta: [],
                ),
            );
            $record = $this->resultFinalizer->finalize($record, $lifecycle);
            $record->update([
                'provider_request_id' => $submission->providerRequestId,
                'provider_job_id' => $submission->providerJobId,
                'submitted_at' => now(),
            ]);
            $record->refresh();

            return $record;
        }

        $record = $this->stateTransitionService->applySubmission($record, $submission);

        return $record;
    }

    public function asController(GenerateRequest $request): ImageGenerationAcceptedResource
    {
        $validated = $request->validated();

        $uploadLookup = [];
        if (isset($validated['input_images']) && is_array($validated['input_images'])) {
            $uploadIds = [];
            foreach ($validated['input_images'] as $img) {
                if (($img['type'] ?? null) === 'upload_id' && is_string($img['payload'] ?? null)) {
                    $uploadIds[] = $img['payload'];
                }
            }

            if ($uploadIds !== []) {
                $uploadLookup = ImageUploadRecord::query()
                    ->whereIn('id', $uploadIds)
                    ->get()
                    ->keyBy(fn (ImageUploadRecord $r): string => (string) $r->getKey())
                    ->all();

                $totalSize = 0;
                foreach ($uploadIds as $uploadId) {
                    $upload = $uploadLookup[$uploadId] ?? null;
                    if ($upload !== null) {
                        $totalSize += $upload->size;
                    }
                }

                if ($totalSize > self::MAX_UPLOAD_AGGREGATE_BYTES) {
                    throw ValidationException::withMessages([
                        'input_images' => ['The total size of uploaded images exceeds the maximum allowed aggregate budget.'],
                    ]);
                }
            }
        }

        $inputImages = null;
        if (isset($validated['input_images']) && is_array($validated['input_images'])) {
            $inputImages = [];
            foreach ($validated['input_images'] as $i => $img) {
                $type = InputImageType::from($img['type']);

                if ($type === InputImageType::UploadId) {
                    $upload = $uploadLookup[$img['payload']] ?? null;

                    if ($upload === null) {
                        throw ValidationException::withMessages([
                            "input_images.{$i}.payload" => ['Upload record not found.'],
                        ]);
                    }

                    $disk = Storage::disk($upload->disk);
                    $content = $disk->get($upload->file_path);

                    if ($content === null) {
                        throw ValidationException::withMessages([
                            "input_images.{$i}.payload" => ['Upload record file is no longer available.'],
                        ]);
                    }

                    $inputImages[] = new InputImageData(
                        type: InputImageType::Base64,
                        payload: base64_encode($content),
                        reference: $img['reference'] ?? null,
                        mimeType: $img['mime_type'] ?? $upload->mime_type,
                        uploadId: (string) $upload->getKey(),
                    );

                    continue;
                }

                $inputImages[] = new InputImageData(
                    type: $type,
                    payload: $img['payload'],
                    reference: $img['reference'] ?? null,
                    mimeType: $img['mime_type'] ?? null,
                );
            }
        }

        $dimensions = null;
        if (isset($validated['dimensions']) && is_array($validated['dimensions'])) {
            $dimensions = new ImageDimensionsData(
                width: (int) $validated['dimensions']['width'],
                height: (int) $validated['dimensions']['height'],
            );
        }

        $dto = new ImageGenerationRequestData(
            model: $validated['model'],
            prompt: $validated['prompt'],
            webhookUrl: $validated['webhook_url'],
            inputImages: $inputImages,
            resolution: $validated['resolution'] ?? null,
            dimensions: $dimensions,
            aspectRatio: $validated['aspect_ratio'] ?? null,
            format: $validated['format'] ?? null,
            quality: isset($validated['quality']) ? (int) $validated['quality'] : null,
            modelSettings: $validated['model_settings'] ?? null,
        );

        $record = $this->handle($dto, $validated);

        return new ImageGenerationAcceptedResource($record);
    }
}
