<?php

declare(strict_types=1);

namespace App\Listeners\Billing;

use App\Events\Billing\CompanyPostedBalanceChanged;
use App\Jobs\ProcessAutoRechargeTriggerJob;
use App\Services\Billing\Money;
use App\Services\Billing\Payments\BillingPaymentsConfig;

final readonly class ArmAutoRechargeOnPostedBalanceChange
{
    public function __construct(private BillingPaymentsConfig $payments) {}

    public function handle(CompanyPostedBalanceChanged $event): void
    {
        if (! $this->payments->enabled() || ! $this->payments->paymentsConfigured()) {
            return;
        }

        if (Money::fromDecimal($event->after)->compare(Money::fromDecimal($event->before)) >= 0) {
            return;
        }

        ProcessAutoRechargeTriggerJob::dispatch(
            $event->companyId,
            $event->before,
            $event->after,
            $event->revision,
        )
            ->onQueue($this->payments->queue())
            ->afterCommit();
    }
}
