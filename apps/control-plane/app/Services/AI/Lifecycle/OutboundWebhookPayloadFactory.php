<?php

declare(strict_types=1);

namespace App\Services\AI\Lifecycle;

use App\Models\ImageGenerationRequestRecord;
use App\Services\Media\MediaBillingAggregateService;

final class OutboundWebhookPayloadFactory
{
    /**
     * @return array<string, mixed>
     */
    public function make(ImageGenerationRequestRecord $record): array
    {
        $payload = [
            'id' => (string) $record->getKey(),
            'status' => $record->status,
            'model' => $record->model,
            'provider' => $record->provider,
            'initial_provider' => $record->initial_provider,
            'routed' => $record->routed,
            'result' => $record->result_payload,
            'error' => $record->error_payload,
            'completed_at' => $record->completed_at?->toIso8601String(),
        ];

        if ($record->billing_contribution_provenance !== null) {
            $currency = $record->billing_contribution_currency;
            $payload['billing'] = [
                'observation_unit' => 'generation',
                'provenance' => $record->billing_contribution_provenance,
                'amount' => $record->billing_contribution_amount,
                'currency' => $currency,
                'currency_kind' => $currency === MediaBillingAggregateService::UNKNOWN_CURRENCY
                    ? 'non_currency_unknown_bucket'
                    : 'currency',
                'cost_category' => $record->billing_contribution_category,
            ];
        }

        if ($record->price_amount_micros !== null) {
            $amount = MediaBillingAggregateService::decimalFromMicros((int) $record->price_amount_micros);
            if ($amount !== null) {
                $payload['price'] = [
                    'amount' => substr($amount, 0, -6),
                    'currency' => $record->price_currency,
                    'source' => $record->price_source,
                ];
            }
        }

        return $payload;
    }
}
