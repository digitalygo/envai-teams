<?php

declare(strict_types=1);

namespace App\Services\Billing;

use App\Models\BillingMediaAggregate;
use App\Models\BillingReservation;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

final class BillingMediaAggregateService
{
    public function apply(
        BillingReservation $reservation,
        bool $known,
        Money $amount,
        string $previousState,
        Money $previousAggregated,
    ): void {
        $previous = in_array($previousState, ['priced', 'unknown'], true) ? $previousState : null;
        $next = $known ? 'priced' : 'unknown';

        if ($previous === 'priced' && $next === 'unknown') {
            throw new BillingException('billing_settlement_regression', 409);
        }

        $aggregate = $this->lockGroup($reservation);
        $max = Money::fromDecimal((string) $reservation->max_amount);

        if ($previous === null && $next === 'priced') {
            $this->adjust($aggregate, $amount, 1, 0, Money::zero(), 0);
        } elseif ($previous === null && $next === 'unknown') {
            $this->adjust($aggregate, Money::zero(), 0, 1, $max, 1);
        } elseif ($previous === 'unknown' && $next === 'priced') {
            $this->adjust($aggregate, $amount, 1, -1, $max->negate(), -1);
        } elseif ($previous === 'priced' && $next === 'priced') {
            $this->adjust($aggregate, $amount->subtract($previousAggregated), 0, 0, Money::zero(), 0);
        }

        $reservation->forceFill([
            'media_aggregate_state' => $next,
            'media_aggregated_amount' => $known ? $amount->toDecimalString() : Money::zero()->toDecimalString(),
        ])->save();
    }

    public function release(BillingReservation $reservation): void
    {
        $state = (string) ($reservation->media_aggregate_state ?? '');

        if ($state === 'priced') {
            throw new BillingException('billing_settlement_regression', 409);
        }

        if ($state !== 'unknown') {
            return;
        }

        $aggregate = $this->lockGroup($reservation);
        $max = Money::fromDecimal((string) $reservation->max_amount);

        $this->adjust($aggregate, Money::zero(), 0, -1, $max->negate(), -1);

        $reservation->forceFill([
            'media_aggregate_state' => null,
            'media_aggregated_amount' => Money::zero()->toDecimalString(),
        ])->save();
    }

    public function applyLegacyPriced(BillingReservation $reservation, Money $amount): void
    {
        $this->apply($reservation, true, $amount, '', Money::zero());
    }

    public function applyLegacyUnknown(BillingReservation $reservation): void
    {
        $this->apply($reservation, false, Money::zero(), '', Money::zero());
    }

    private function adjust(
        BillingMediaAggregate $aggregate,
        Money $pricedDelta,
        int $pricedObservations,
        int $unknownObservations,
        Money $heldDelta,
        int $heldObservations,
    ): void {
        DB::update(
            'UPDATE billing_media_aggregates
             SET priced_total = priced_total + CAST(? AS NUMERIC(30,12)),
                 held_total = held_total + CAST(? AS NUMERIC(30,12)),
                 priced_observations = priced_observations + ?,
                 unknown_observations = unknown_observations + ?,
                 held_observations = held_observations + ?,
                 updated_at = ?
             WHERE id = ?',
            [
                $pricedDelta->toDecimalString(),
                $heldDelta->toDecimalString(),
                $pricedObservations,
                $unknownObservations,
                $heldObservations,
                now(),
                $aggregate->getKey(),
            ],
        );
    }

    private function lockGroup(BillingReservation $reservation): BillingMediaAggregate
    {
        $day = $reservation->media_admission_day?->toDateString();
        $category = (string) $reservation->media_category;

        if ($day === null || $category === '') {
            throw new BillingException('billing_media_source_unbound', 409);
        }

        $now = now();

        DB::table('billing_media_aggregates')->insertOrIgnore([
            'id' => 'bma_'.(string) Str::ulid(),
            'company_id' => $reservation->company_id,
            'project_id' => $reservation->project_id,
            'api_key_id' => $reservation->api_key_id,
            'admission_day' => $day,
            'currency' => BillingConfig::CURRENCY,
            'cost_category' => $category,
            'priced_total' => '0.000000000000',
            'held_total' => '0.000000000000',
            'priced_observations' => 0,
            'unknown_observations' => 0,
            'held_observations' => 0,
            'created_at' => $now,
            'updated_at' => $now,
        ]);

        return BillingMediaAggregate::query()
            ->where('company_id', $reservation->company_id)
            ->where('project_id', $reservation->project_id)
            ->where('api_key_id', $reservation->api_key_id)
            ->where('admission_day', $day)
            ->where('currency', BillingConfig::CURRENCY)
            ->where('cost_category', $category)
            ->lockForUpdate()
            ->firstOrFail();
    }
}
