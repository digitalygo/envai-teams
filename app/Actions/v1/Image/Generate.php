<?php

declare(strict_types=1);

namespace App\Actions\v1\Image;

use App\Http\Requests\v1\Image\GenerateRequest;
use App\Http\Resources\v1\Image\ImageGenerationAcceptedResource;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Requests\ImageDimensionsData;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Requests\InputImageData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Enums\InputImageType;
use App\Services\AI\Lifecycle\StateTransitionService;
use App\Services\AI\ProviderDispatcher;
use Illuminate\Support\Str;
use Lorisleiva\Actions\Concerns\AsAction;

final class Generate
{
    use AsAction;

    public function __construct(
        private readonly ProviderDispatcher $providerDispatcher,
        private readonly StateTransitionService $stateTransitionService,
    ) {}

    public function handle(ImageGenerationRequestData $data): ImageGenerationRequestRecord
    {
        $pair = $this->providerDispatcher->resolve($data->model);

        $normalized = $pair->modelDriver->normalizeRequest($data);
        $payload = $pair->modelDriver->buildProviderPayload($normalized);

        $record = new ImageGenerationRequestRecord;
        $record->model = $data->model;
        $record->webhook_url = $data->webhookUrl;
        $record->callback_token = (string) Str::uuid();
        $record->request_payload = $data->toArray();
        $record->status = GenerationStatus::Accepted;
        $record->provider = $pair->providerDriver->key();
        $record->provider_driver = $pair->providerDriver::class;
        $record->model_driver = $pair->modelDriver::class;
        $record->effective_payload = $normalized->toArray();
        $record->save();

        $submission = $pair->providerDriver->submit($record, $pair->modelDriver, $payload);
        $record = $this->stateTransitionService->applySubmission($record, $submission);

        return $record;
    }

    public function asController(GenerateRequest $request): ImageGenerationAcceptedResource
    {
        $validated = $request->validated();

        $inputImages = null;
        if (isset($validated['input_images']) && is_array($validated['input_images'])) {
            $inputImages = array_map(
                fn (array $img): InputImageData => new InputImageData(
                    type: InputImageType::from($img['type']),
                    payload: $img['payload'],
                    reference: $img['reference'] ?? null,
                    mimeType: $img['mime_type'] ?? null,
                ),
                $validated['input_images'],
            );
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

        $record = $this->handle($dto);

        return new ImageGenerationAcceptedResource($record);
    }
}
