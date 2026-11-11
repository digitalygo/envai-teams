<?php

declare(strict_types=1);

namespace App\Jobs;

use App\Services\Billing\Payments\StripeWebhookProcessor;
use Illuminate\Bus\Queueable;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Bus\Dispatchable;
use Illuminate\Queue\InteractsWithQueue;
use Illuminate\Queue\SerializesModels;

final class ProcessStripeWebhookJob implements ShouldQueue
{
    use Dispatchable;
    use InteractsWithQueue;
    use Queueable;
    use SerializesModels;

    public int $tries = 3;

    public int $timeout = 60;

    public function __construct(public readonly string $receiptId) {}

    public function backoff(): array
    {
        return [10, 60];
    }

    public function handle(StripeWebhookProcessor $processor): void
    {
        $processor->process($this->receiptId);
    }
}
