<?php

declare(strict_types=1);

namespace App\Providers;

use App\Console\Commands\BillingPaymentsWorkerCommand;
use App\Events\Billing\CompanyPostedBalanceChanged;
use App\Listeners\Billing\ArmAutoRechargeOnPostedBalanceChange;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\Facades\Schedule;
use Illuminate\Support\ServiceProvider;

final class BillingPaymentsServiceProvider extends ServiceProvider
{
    public function boot(): void
    {
        Event::listen(
            CompanyPostedBalanceChanged::class,
            ArmAutoRechargeOnPostedBalanceChange::class,
        );

        if (! $this->app->runningInConsole()) {
            return;
        }

        $this->app->booted(function (): void {
            Schedule::command(BillingPaymentsWorkerCommand::class, ['--auto-recharge'])
                ->everyMinute()
                ->withoutOverlapping(10);

            Schedule::command(BillingPaymentsWorkerCommand::class, ['--reconcile', '--limit=50'])
                ->hourly()
                ->withoutOverlapping(10);
        });
    }
}
