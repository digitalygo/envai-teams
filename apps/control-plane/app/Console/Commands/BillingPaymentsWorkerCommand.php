<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Services\Billing\Payments\AutoRechargeWorker;
use App\Services\Billing\Payments\BillingPaymentsConfig;
use App\Services\Billing\Payments\StripeWebhookProcessor;
use Illuminate\Console\Command;

final class BillingPaymentsWorkerCommand extends Command
{
    protected $signature = 'billing:payments-worker
        {--auto-recharge : Scan armed automatic top-up episodes}
        {--reconcile : Requeue failed or stuck Stripe webhook receipts}
        {--limit=50 : Maximum records per operation}';

    protected $description = 'Run the payment worker hooks for automatic top-ups and Stripe webhook reconciliation';

    public function handle(
        BillingPaymentsConfig $payments,
        AutoRechargeWorker $autoRecharge,
        StripeWebhookProcessor $webhooks,
    ): int {
        $limit = max(1, (int) $this->option('limit'));
        $autoRechargeRequested = (bool) $this->option('auto-recharge');
        $reconcileRequested = (bool) $this->option('reconcile');
        $runBoth = ! $autoRechargeRequested && ! $reconcileRequested;

        if (! $payments->enabled()) {
            $this->info('billing payments are disabled');

            return self::SUCCESS;
        }

        if ($autoRechargeRequested || $runBoth) {
            $count = $autoRecharge->dispatchArmed(min($limit, $payments->autoRechargeScanLimit()));
            $this->info('automatic top-up jobs dispatched: '.$count);
        }

        if ($reconcileRequested || $runBoth) {
            $count = $webhooks->retryFailed($limit);
            $this->info('stripe webhook receipts requeued: '.$count);
        }

        return self::SUCCESS;
    }
}
