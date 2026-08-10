<?php

declare(strict_types=1);

namespace App\Services\AI\Base;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\PriceData;
use App\Services\AI\Helpers\AspectRatioNormalizer;
use App\Services\AI\Helpers\CanonicalResolutionTier;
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
        protected CanonicalResolutionTier $canonicalResolutionTier,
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

    /**
     * Whether this model is publicly available for routing and catalog exposure.
     * Set to false to temporarily hide a model without deleting code.
     */
    public static function isPubliclyAvailable(): bool
    {
        return true;
    }

    /**
     * Returns the alternative canonical field that this driver can
     * deterministically adapt the given field into, or null if no
     * adaptation path exists.
     */
    public function deterministicAdaptationPath(string $canonicalField): ?string
    {
        if ($canonicalField === 'resolution' && $this->supportsResolutionAsQualityMode()) {
            return 'quality_mode';
        }

        if ($canonicalField === 'resolution' && in_array('dimensions', $this->supportedFields(), true)) {
            return 'dimensions';
        }

        if ($canonicalField === 'dimensions' && in_array('aspect_ratio', $this->supportedFields(), true) && ! $this->supportsResolutionAsQualityMode()) {
            return 'aspect_ratio';
        }

        return null;
    }

    protected function supportsResolutionAsQualityMode(): bool
    {
        return false;
    }

    protected static function mapResolutionToQualityMode(string $resolution): string
    {
        return match ($resolution) {
            '0.5k', '1k' => 'low',
            '2k' => 'medium',
            '3k', '4k' => 'high',
            default => 'medium',
        };
    }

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
