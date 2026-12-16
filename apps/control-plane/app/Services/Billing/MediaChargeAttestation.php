<?php

declare(strict_types=1);

namespace App\Services\Billing;

use App\Models\BillingReservation;
use App\Models\ImageGenerationRequestRecord;

final class MediaChargeAttestation
{
    public const string KEY = '_envai_verified_charge_v1';

    public static function verifiedAmount(ImageGenerationRequestRecord $request, BillingReservation $reservation): ?Money
    {
        $snapshot = $request->price_breakdown[self::KEY] ?? null;
        if (! is_array($snapshot) || count($snapshot) !== 3 || ! self::bound($request, $reservation)
            || ! is_string($snapshot['amount'] ?? null) || ! preg_match('/^(?:0|[1-9][0-9]{0,17})\.[0-9]{12}$/D', $snapshot['amount'])
            || ! in_array($snapshot['currency'] ?? null, ['USD', 'EUR'], true)
            || ! is_int($snapshot['frozen_at'] ?? null)
            || $snapshot['frozen_at'] < $request->created_at->getTimestamp()
            || $snapshot['frozen_at'] >= $request->expires_at->getTimestamp()
            || $reservation->settlement_key !== self::bindingKey($request, $reservation, $snapshot)) {
            return null;
        }

        return Money::fromDecimal($snapshot['amount']);
    }

    public static function bound(ImageGenerationRequestRecord $request, BillingReservation $reservation): bool
    {
        return $reservation->source_kind === BillingReservation::SOURCE_MEDIA_GENERATION
            && $reservation->source_id === $request->getKey()
            && $reservation->image_generation_request_id === $request->getKey()
            && $reservation->project_id === $request->project_id
            && $reservation->api_key_id === $request->api_key_id
            && $reservation->media_admission_day?->toDateString() === $request->created_at->copy()->utc()->toDateString()
            && $reservation->media_category === SourceBindingValidator::MEDIA_CATEGORY
            && $reservation->status === BillingReservation::STATUS_HELD
            && $reservation->media_aggregate_state === null && $reservation->settled_amount === null;
    }

    public static function bindingKey(ImageGenerationRequestRecord $request, BillingReservation $reservation, array $snapshot): string
    {
        return 'media-charge-v1:'.hash('sha256', json_encode([
            $request->getKey(), $request->created_at->getTimestamp(), $request->expires_at->getTimestamp(),
            $reservation->getKey(), $reservation->company_id, $reservation->project_id, $reservation->api_key_id,
            $reservation->project_period_id, $reservation->api_key_period_id, $reservation->max_amount,
            $snapshot['amount'], $snapshot['currency'], $snapshot['frozen_at'],
        ], JSON_THROW_ON_ERROR));
    }
}
