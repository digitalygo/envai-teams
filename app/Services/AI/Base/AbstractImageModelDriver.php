<?php

declare(strict_types=1);

namespace App\Services\AI\Base;

use App\Services\AI\Contracts\GeneratesImages;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Exceptions\ProviderResponseException;

abstract class AbstractImageModelDriver extends AbstractModelDriver implements GeneratesImages
{
    public static function capability(): string
    {
        return 'images';
    }

    public function supportsSvgFormat(): bool
    {
        return false;
    }

    protected function validateSupportedFields(ImageGenerationRequestData $request): void
    {
        $fields = $this->supportedFields();

        $requestData = [
            'input_images' => $request->inputImages,
            'resolution' => $request->resolution,
            'dimensions' => $request->dimensions,
            'aspect_ratio' => $request->aspectRatio,
            'format' => $request->format,
            'quality' => $request->quality,
        ];

        foreach ($requestData as $field => $value) {
            if ($value === null) {
                continue;
            }
            if (! in_array($field, $fields, true)) {
                throw new ProviderResponseException(
                    "Field '{$field}' is not supported by model '".static::model()."'.",
                    meta: ['field' => $field, 'model' => static::model()],
                );
            }
        }

        if ($request->format === 'svg' && ! $this->supportsSvgFormat()) {
            throw new ProviderResponseException(
                "Model '".static::model()."' does not support svg format.",
                meta: ['field' => 'format', 'model' => static::model()],
            );
        }
    }
}
