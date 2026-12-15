<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Image;

use App\Models\ImageGenerationSummary;
use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class ImageSummaryResource extends JsonResource
{
    public function __construct(
        ImageGenerationSummary $resource,
        private readonly ?array $cost = null,
    ) {
        parent::__construct($resource);
    }

    public function toArray(Request $request): array
    {
        $summary = $this->resource;
        $provider = $summary->provider;

        return [
            'id' => (string) $summary->getKey(),
            'project_id' => (string) $summary->project_id,
            'model' => (string) $summary->model,
            'provider' => is_string($provider) && $provider !== '' ? $provider : null,
            'status' => (string) $summary->status,
            'created_at' => $summary->created_at?->utc()->toIso8601String(),
            'submitted_at' => $summary->submitted_at?->utc()->toIso8601String(),
            'completed_at' => $summary->completed_at?->utc()->toIso8601String(),
            'expires_at' => $summary->expires_at?->utc()->toIso8601String(),
            'queue_ms' => $summary->queue_ms !== null ? (int) $summary->queue_ms : null,
            'run_ms' => $summary->run_ms !== null ? (int) $summary->run_ms : null,
            'total_ms' => $summary->total_ms !== null ? (int) $summary->total_ms : null,
            'cost' => $this->cost,
        ];
    }
}
