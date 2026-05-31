<?php

declare(strict_types=1);

namespace App\Services\AI\Data\Requests;

final readonly class ImageGenerationRequestData
{
    /**
     * @param  InputImageData[]|null  $inputImages
     * @param  array<string, mixed>|null  $modelSettings
     */
    public function __construct(
        public string $model,
        public string $prompt,
        public string $webhookUrl,
        public ?array $inputImages = null,
        public ?string $resolution = null,
        public ?ImageDimensionsData $dimensions = null,
        public ?string $aspectRatio = null,
        public ?string $format = null,
        public ?int $quality = null,
        public ?array $modelSettings = null,
        public ?float $inputMegapixels = null,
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
            'input_images' => $this->inputImages !== null ? array_map(fn (InputImageData $img) => [
                'type' => $img->type->value,
                'payload' => $img->payload,
                'reference' => $img->reference,
                'mime_type' => $img->mimeType,
            ], $this->inputImages) : null,
            'resolution' => $this->resolution,
            'dimensions' => $this->dimensions?->toArray(),
            'aspect_ratio' => $this->aspectRatio,
            'format' => $this->format,
            'quality' => $this->quality,
            'model_settings' => $this->modelSettings,
            'input_megapixels' => $this->inputMegapixels,
        ], fn ($v) => $v !== null);
    }
}
