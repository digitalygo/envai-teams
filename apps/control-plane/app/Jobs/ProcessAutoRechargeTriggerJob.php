<?php

declare(strict_types=1);

namespace App\Jobs;

use App\Services\Billing\Payments\AutoRechargeEpisodeArmer;
use Illuminate\Bus\Queueable;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Bus\Dispatchable;
use Illuminate\Queue\InteractsWithQueue;
use Illuminate\Queue\SerializesModels;

final class ProcessAutoRechargeTriggerJob implements ShouldQueue
{
    use Dispatchable;
    use InteractsWithQueue;
    use Queueable;
    use SerializesModels;

    public int $tries = 3;

    public int $timeout = 30;

    public function __construct(
        public readonly string $companyId,
        public readonly string $before,
        public readonly string $after,
        public readonly string $revision,
    ) {}

    public function backoff(): array
    {
        return [30, 120];
    }

    public function handle(AutoRechargeEpisodeArmer $armer): void
    {
        $armer->armForPostedBalance($this->companyId, $this->before, $this->after, $this->revision);
    }
}
