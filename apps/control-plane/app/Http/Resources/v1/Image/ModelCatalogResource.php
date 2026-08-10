<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Image;

use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class ModelCatalogResource extends JsonResource
{
    /**
     * @return array<string, mixed>
     */
    public function toArray(Request $request): array
    {
        return [
            'model' => $this->resource['model'],
            'providers' => $this->resource['providers'],
            'price_classes' => $this->resource['price_classes'],
            'model_settings' => $this->resource['model_settings'] ?? [],
        ];
    }
}
