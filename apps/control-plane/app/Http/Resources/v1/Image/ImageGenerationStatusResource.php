<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Image;

use App\Services\Billing\FallbackBillingPolicy;
use App\Services\Media\MediaBillingAggregateService;
use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class ImageGenerationStatusResource extends JsonResource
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
            'created_at' => $this->resource->created_at?->toIso8601String(),
            'submitted_at' => $this->resource->submitted_at?->toIso8601String(),
            'completed_at' => $this->resource->completed_at?->toIso8601String(),
            'expires_at' => $this->resource->expires_at?->toIso8601String(),
        ];

        if ($this->resource->result_payload !== null && $this->resource->result_payload !== []) {
            $data['result'] = $this->resource->result_payload;
        }

        if ($this->resource->error_payload !== null && $this->resource->error_payload !== []) {
            $data['error'] = $this->resource->error_payload;
        }

        if ($this->resource->result_files !== null && $this->resource->result_files !== []) {
            $data['files'] = array_values(array_map(fn (array $file): array => array_filter([
                'artifact_id' => $file['artifact_id'] ?? null,
                'mime_type' => $file['mime_type'] ?? null,
                'size' => $file['size'] ?? null,
                'download_url' => $file['download_url'] ?? null,
            ], fn ($value): bool => $value !== null), $this->resource->result_files));
        }

        if ($this->resource->billing_contribution_provenance !== null) {
            $currency = $this->resource->billing_contribution_currency;
            $billing = [
                'observation_unit' => 'generation',
                'provenance' => $this->resource->billing_contribution_provenance,
                'amount' => $this->resource->billing_contribution_amount,
                'currency' => $currency,
                'currency_kind' => $currency === MediaBillingAggregateService::UNKNOWN_CURRENCY
                    ? 'non_currency_unknown_bucket'
                    : 'currency',
                'cost_category' => $this->resource->billing_contribution_category,
            ];

            $customerCharge = app(FallbackBillingPolicy::class)->resolveCustomerCharge($this->resource);
            if ($customerCharge !== null) {
                $billing['customer_charge'] = $customerCharge;
            }

            $data['billing'] = $billing;
        }

        if ($this->resource->price_amount_micros !== null) {
            $amount = MediaBillingAggregateService::decimalFromMicros((int) $this->resource->price_amount_micros);
            $data['price'] = [
                'amount' => $amount === null ? null : substr($amount, 0, -6),
                'currency' => $this->resource->price_currency,
                'source' => $this->resource->price_source,
            ];
        }

        if ($this->resource->usage !== null) {
            $data['usage'] = $this->resource->usage;
        }

        if ($this->resource->cost_usd !== null) {
            $data['cost_usd'] = (float) $this->resource->cost_usd;
        }

        if ($this->resource->duration_ms !== null) {
            $data['duration_ms'] = $this->resource->duration_ms;
        }

        $idempotencyKeyHash = $this->resource->idempotency_key_hash;

        if (is_string($idempotencyKeyHash) && preg_match('/^[a-f0-9]{64}$/D', $idempotencyKeyHash) === 1) {
            $data['idempotency_key_hash'] = $idempotencyKeyHash;
        }

        return $data;
    }
}
