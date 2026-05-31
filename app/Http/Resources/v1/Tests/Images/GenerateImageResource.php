<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Tests\Images;

use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class GenerateImageResource extends JsonResource
{
    /**
     * @return array<string, mixed>
     */
    public function toArray(Request $request): array
    {
        return [
            'status' => $this->resource['status'],
            'prompt' => $this->resource['prompt'],
            'model_code' => $this->resource['model_code'],
            'files_count' => $this->resource['files_count'],
            'files' => $this->resource['files'],
            'received_at' => $this->resource['received_at'],
        ];
    }
}
