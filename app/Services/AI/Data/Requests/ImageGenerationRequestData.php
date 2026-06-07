<?php

declare(strict_types=1);

namespace App\Services\AI\Data\Requests;

final readonly class ImageGenerationRequestData
{
    /**
     * @param  InputImageData[]|null  $inputImages
     * @param  array<string, mixed>|null  $modelSettings
     * @param  list<string>|null  $providers
     */
    public function __construct(
        public string $model,
        public string $prompt,
        public string $webhookUrl,
        public ?array $inputImages = null,
        public ?InputImageData $inputImage = null,
        public ?InputImageData $maskImage = null,
        public ?InputImageData $objectsImage = null,
        public ?string $resolution = null,
        public ?ImageDimensionsData $dimensions = null,
        public ?string $aspectRatio = null,
        public ?string $format = null,
        public ?int $quality = null,
        public ?array $modelSettings = null,
        public ?float $inputMegapixels = null,
        public ?array $providers = null,
    ) {}

    /**
     * @return array<string, mixed>
     */
    public function toArray(): array
    {
        return array_filter([
            'model' => $this->model,
            'prompt' => $this->prompt,
            'webhook_url' => $this->webhookUrl,
            'input_images' => $this->inputImages !== null ? array_map(fn (InputImageData $img) => $img->toArray(), $this->inputImages) : null,
            'input_image' => $this->inputImage?->toArray(),
            'mask_image' => $this->maskImage?->toArray(),
            'objects_image' => $this->objectsImage?->toArray(),
            'resolution' => $this->resolution,
            'dimensions' => $this->dimensions?->toArray(),
            'aspect_ratio' => $this->aspectRatio,
            'format' => $this->format,
            'quality' => $this->quality,
            'model_settings' => $this->modelSettings,
            'input_megapixels' => $this->inputMegapixels,
            'providers' => $this->providers,
        ], fn ($v) => $v !== null);
    }
}
