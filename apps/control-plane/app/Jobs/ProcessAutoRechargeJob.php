<?php

declare(strict_types=1);

namespace App\Jobs;

use App\Services\Billing\Payments\AutoRechargePaymentService;
use Illuminate\Bus\Queueable;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Bus\Dispatchable;
use Illuminate\Queue\InteractsWithQueue;
use Illuminate\Queue\SerializesModels;

final class ProcessAutoRechargeJob implements ShouldQueue
{
    use Dispatchable;
    use InteractsWithQueue;
    use Queueable;
    use SerializesModels;

    public int $tries = 3;

    public int $timeout = 60;

    public function __construct(public readonly string $companyId) {}

    public function backoff(): array
    {
        return [30, 120];
    }

    public function handle(AutoRechargePaymentService $payments): void
    {
        $payments->attempt($this->companyId);
    }
}
