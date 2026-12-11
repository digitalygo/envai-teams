<?php

declare(strict_types=1);

namespace App\Services\Billing\Payments;

use App\Models\BillingAutoRechargeSetting;
use App\Services\Billing\BillingWalletService;
use Carbon\CarbonImmutable;

final class AutoRechargeStateWriter
{
    public function __construct(private readonly BillingWalletService $wallets) {}

    public function settled(string $companyId): void
    {
        $this->write($companyId, BillingAutoRechargeSetting::STATE_IDLE, true);
    }

    public function failed(string $companyId): void
    {
        $this->write($companyId, BillingAutoRechargeSetting::STATE_IDLE, true);
    }

    public function pending(string $companyId): void
    {
        $this->write($companyId, BillingAutoRechargeSetting::STATE_PENDING, false);
    }

    public function unknown(string $companyId): void
    {
        $this->write($companyId, BillingAutoRechargeSetting::STATE_UNKNOWN, false);
    }

    private function write(string $companyId, string $state, bool $closeEpisode): void
    {
        $this->wallets->lockOrCreate($companyId);
        $setting = BillingAutoRechargeSetting::query()
            ->where('company_id', $companyId)
            ->lockForUpdate()
            ->first();

        if ($setting === null || ! $setting->enabled) {
            return;
        }

        $now = CarbonImmutable::now('UTC');

        $setting->forceFill([
            'state' => $state,
            'armed' => false,
            'armed_at' => null,
            'episode_closed_at' => $closeEpisode ? ($setting->episode_closed_at ?? $now) : $setting->episode_closed_at,
        ])->save();
    }
}
