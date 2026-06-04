<?php

declare(strict_types=1);

namespace App\Services\AI\Base;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\PriceData;
use App\Services\AI\Helpers\AspectRatioNormalizer;
use App\Services\AI\Helpers\ImageFormatConverter;
use App\Services\AI\Helpers\ImageInputNormalizer;
use App\Services\AI\Helpers\ResolutionNormalizer;

abstract class AbstractModelDriver
{
    public function __construct(
        protected AspectRatioNormalizer $aspectRatioNormalizer,
        protected ResolutionNormalizer $resolutionNormalizer,
        protected ImageInputNormalizer $imageInputNormalizer,
        protected ImageFormatConverter $imageFormatConverter,
    ) {}

    abstract public static function model(): string;

    abstract public static function canonicalModel(): string;

    abstract public static function provider(): string;

    abstract public static function capability(): string;

    abstract public static function upstreamModel(): string;

    /**
     * @return array<int, string>
     */
    abstract public function supportedFields(): array;

    /**
     * @return array<int, string>
     */
    abstract public function requiredFields(): array;

    /**
     * @return array<string, mixed>
     */
    abstract public function defaultValues(): array;

    /**
     * @return array<string, array{type: string, default: mixed, required?: bool}>
     */
    abstract public function modelSettingsSchema(): array;

    abstract public function normalizeRequest(ImageGenerationRequestData $request): ImageGenerationRequestData;

    /**
     * @param  array<string, mixed>  $rawPayload
     */
    public function getPrice(ImageGenerationRequestRecord $record, ImageGenerationResponseData $response, array $rawPayload): ?PriceData
    {
        return $this->calculatePrice($record, $response);
    }

    abstract public function calculatePrice(ImageGenerationRequestRecord $record, ImageGenerationResponseData $response): ?PriceData;

    /**
     * @return array<string, array{key: string, label: string, amount_micros: int|null, currency: string|null, source: string|null}>
     */
    public static function catalogPricingSchema(): array
    {
        return [];
    }
}
