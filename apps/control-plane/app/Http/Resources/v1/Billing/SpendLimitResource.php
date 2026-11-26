<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Billing;

use App\Services\Billing\Data\SpendLimitSnapshot;
use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class SpendLimitResource extends JsonResource
{
    public function toArray(Request $request): array
    {
        return $this->resource instanceof SpendLimitSnapshot ? $this->resource->toArray() : [];
    }
}
