<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Project;

use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class ActivityAnalyticsResource extends JsonResource
{
    public function toArray(Request $request): array
    {
        return [
            'window' => $this->resource['window'],
            'coverage' => $this->resource['coverage'],
            'daily' => $this->resource['daily'],
            'event_types' => $this->resource['event_types'],
            'tools' => $this->resource['tools'],
            'failures' => $this->resource['failures'],
            'durations' => $this->resource['durations'],
            'file_reads' => $this->resource['file_reads'],
        ];
    }
}
