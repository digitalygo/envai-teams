<?php

declare(strict_types=1);

namespace App\Services\AI\Lifecycle;

use App\Models\ImageGenerationRequestRecord;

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

        if ($record->price_amount_micros !== null) {
            $payload['price'] = [
                'amount' => number_format((int) $record->price_amount_micros / 1_000_000, 6, '.', ''),
                'currency' => $record->price_currency,
                'source' => $record->price_source,
            ];
        }

        return $payload;
    }
}
