<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Image;

use App\Services\Media\MediaBillingAggregateService;
use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class ImageGenerationAcceptedResource extends JsonResource
{
    /**
     * @return array<string, mixed>
     */
    public function toArray(Request $request): array
    {
        $data = [
            'id' => (string) $this->resource->getKey(),
            'status' => $this->resource->status,
            'provider' => $this->resource->provider,
            'initial_provider' => $this->resource->initial_provider,
            'routed' => $this->resource->routed,
            'model' => $this->resource->model,
            'webhook_url' => $this->resource->webhook_url,
            'status_url' => url("/api/v1/images/generations/{$this->resource->getKey()}"),
            'created_at' => $this->resource->created_at?->toIso8601String(),
            'expires_at' => $this->resource->expires_at?->toIso8601String(),
        ];

        if ($this->resource->billing_contribution_provenance !== null) {
            $currency = $this->resource->billing_contribution_currency;
            $data['billing'] = [
                'observation_unit' => 'generation',
                'provenance' => $this->resource->billing_contribution_provenance,
                'amount' => $this->resource->billing_contribution_amount,
                'currency' => $currency,
                'currency_kind' => $currency === MediaBillingAggregateService::UNKNOWN_CURRENCY
                    ? 'non_currency_unknown_bucket'
                    : 'currency',
                'cost_category' => $this->resource->billing_contribution_category,
            ];
        }

        return $data;
    }

    public function toResponse($request)
    {
        return parent::toResponse($request)->setStatusCode(202);
    }
}
