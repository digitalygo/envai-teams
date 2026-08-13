<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Model;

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
            'object' => $this->resource['object'],
            'data' => $this->resource['data'],
            'defaults' => $this->resource['defaults'],
        ];
    }
}
