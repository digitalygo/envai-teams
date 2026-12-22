<?php

declare(strict_types=1);

namespace App\Services\Reporting;

use App\Models\BillingReservation;
use App\Services\Billing\BillingConfig;
use App\Services\Wiki\DecimalAmount;
use Illuminate\Database\Query\Builder;
use Illuminate\Support\Facades\DB;

final class CustomerSpend
{
    public function invocationAmounts(?string $projectId = null): Builder
    {
        $query = DB::table('billing_reservations as r')
            ->select(['r.project_id', 'r.invocation_id', 'r.settled_amount as amount'])
            ->where('r.source_kind', BillingReservation::SOURCE_AI_INVOCATION)
            ->where('r.status', BillingReservation::STATUS_SETTLED)
            ->where('r.currency', BillingConfig::CURRENCY)
            ->whereColumn('r.source_id', 'r.invocation_id');

        return $projectId === null ? $query : $query->where('r.project_id', $projectId);
    }

    public static function amount(string|int|null $value): ?array
    {
        return $value === null ? null : [
            'currency' => BillingConfig::CURRENCY,
            'amount' => DecimalAmount::normalize((string) $value),
        ];
    }
}
