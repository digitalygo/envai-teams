<?php

declare(strict_types=1);

namespace App\Services\Billing\Payments;

use App\Jobs\ProcessAutoRechargeJob;
use App\Models\BillingAutoRechargeSetting;
use App\Services\Billing\BillingException;

final class AutoRechargeWorker
{
    public function __construct(private readonly BillingPaymentsConfig $payments) {}

    public function dispatchArmed(int $limit = 50): int
    {
        if (! $this->payments->enabled() || ! $this->payments->paymentsConfigured()) {
            return 0;
        }

        try {
            $this->payments->taxCode();
        } catch (BillingException) {
            return 0;
        }

        $settings = BillingAutoRechargeSetting::query()
            ->where('enabled', true)
            ->whereIn('state', [
                BillingAutoRechargeSetting::STATE_ARMED,
                BillingAutoRechargeSetting::STATE_SUBMITTING,
            ])
            ->orderBy('updated_at')
            ->limit(max(1, $limit))
            ->get();

        foreach ($settings as $setting) {
            ProcessAutoRechargeJob::dispatch((string) $setting->company_id)
                ->onQueue($this->payments->queue());
        }

        return $settings->count();
    }
}
