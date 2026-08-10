<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\System;

use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class HealthResource extends JsonResource
{
    /**
     * @return array<string, mixed>
     */
    public function toArray(Request $request): array
    {
        return [
            'status' => $this->resource['status'],
            'timestamp' => $this->resource['timestamp'],
            'app' => $this->resource['app'],
            'env' => $this->resource['env'],
        ];
    }
}
