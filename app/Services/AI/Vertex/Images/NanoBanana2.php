<?php

declare(strict_types=1);

namespace App\Services\AI\Vertex\Images;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\PriceData;

final class NanoBanana2 extends AbstractVertexImageModelDriver
{
    public static function model(): string
    {
        return 'vertex/google/nano-banana-2';
    }

    public static function canonicalModel(): string
    {
        return 'google/nano-banana-2';
    }

    public static function provider(): string
    {
        return 'vertex';
    }

    public static function upstreamModel(): string
    {
        return 'gemini-3.1-flash-image-preview';
    }

    /**
     * @return array<int, string>
     */
    public function supportedFields(): array
    {
        return ['input_images', 'resolution', 'aspect_ratio', 'format'];
    }

    /**
     * @return array<int, string>
     */
    public function requiredFields(): array
    {
        return [];
    }

    /**
     * @return array<string, mixed>
     */
    public function defaultValues(): array
    {
        return [
            'resolution' => '1K',
            'format' => 'png',
        ];
    }

    /**
     * @return array<string, array{type: string, default: mixed, required?: bool}>
     */
    public function modelSettingsSchema(): array
    {
        return [];
    }

    /**
     * @return array<int, string>
     */
    protected function allowedAspectRatios(): array
    {
        return ['1:1', '1:4', '1:8', '2:3', '3:2', '3:4', '4:1', '4:3', '4:5', '5:4', '8:1', '9:16', '16:9', '21:9', '9:21'];
    }

    /**
     * @return array<int, string>
     */
    protected function resolutionTiers(): array
    {
        return ['1', '2', '4'];
    }

    /**
     * @return array<string, string>
     */
    protected function resolutionMap(): array
    {
        return [
            '1k' => '1K',
            '2k' => '2K',
            '4k' => '4K',
        ];
    }

    public function calculatePrice(ImageGenerationRequestRecord $record, ImageGenerationResponseData $response): ?PriceData
    {
        return null;
    }
}
