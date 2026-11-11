<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Project;

use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class LogFiltersResource extends JsonResource
{
    public function toArray(Request $request): array
    {
        return [
            'types' => $this->resource['types'],
        ];
    }
}
