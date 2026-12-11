<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Cleanup;

use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class CleanupResource extends JsonResource
{
    public function toArray(Request $request): array
    {
        return [
            'resource_type' => $this->resource['resource_type'],
            'resource_id' => $this->resource['resource_id'],
            'cleanup' => $this->resource['cleanup'],
        ];
    }
}
