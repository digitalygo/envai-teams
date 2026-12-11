<?php

declare(strict_types=1);

namespace App\Services\Billing\Payments;

use App\Jobs\ProcessAutoRechargeJob;
use App\Models\BillingAutoRechargeSetting;
use App\Models\BillingTopup;
use App\Models\BillingWallet;
use App\Services\Billing\BillingException;
use App\Services\Billing\BillingWalletService;
use App\Services\Billing\Money;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

final class AutoRechargeEpisodeArmer
{
    public function __construct(
        private readonly BillingPaymentsConfig $payments,
        private readonly BillingWalletService $wallets,
    ) {}

    public function armForPostedBalance(
        string $companyId,
        string $before,
        string $after,
        string $revision,
    ): ?string {
        if (! $this->payments->enabled() || ! $this->payments->paymentsConfigured()) {
            return null;
        }

        try {
            $this->payments->taxCode();
        } catch (BillingException) {
            return null;
        }

        $beforeMoney = Money::fromDecimal($before);
        $afterMoney = Money::fromDecimal($after);

        if ($afterMoney->compare($beforeMoney) >= 0) {
            return null;
        }

        $armedCompanyId = DB::transaction(function () use ($companyId, $beforeMoney): ?string {
            $wallet = BillingWallet::query()
                ->where('company_id', $companyId)
                ->lockForUpdate()
                ->first();

            $setting = BillingAutoRechargeSetting::query()
                ->where('company_id', $companyId)
                ->lockForUpdate()
                ->first();

            if ($wallet === null || $setting === null || ! $setting->enabled) {
                return null;
            }

            if ($this->wallets->requiresFinancialReview($wallet)) {
                return null;
            }

            if (in_array((string) $setting->state, [
                BillingAutoRechargeSetting::STATE_SUBMITTING,
                BillingAutoRechargeSetting::STATE_PENDING,
                BillingAutoRechargeSetting::STATE_UNKNOWN,
            ], true)) {
                return null;
            }

            if ((string) $setting->state === BillingAutoRechargeSetting::STATE_ARMED && $setting->armed) {
                return null;
            }

            if (BillingTopup::query()
                ->where('company_id', $companyId)
                ->where('funding_source', 'automatic')
                ->whereIn('status', BillingTopup::IN_FLIGHT_STATUSES)
                ->exists()) {
                return null;
            }

            $posted = Money::fromDecimal((string) $wallet->balance_amount);
            $threshold = Money::fromDecimal((string) $setting->threshold);

            if ($posted->compare($threshold) >= 0 || $beforeMoney->compare($threshold) < 0) {
                return null;
            }

            $now = now();

            $setting->forceFill([
                'state' => BillingAutoRechargeSetting::STATE_ARMED,
                'armed' => true,
                'episode_id' => 'arep_'.(string) Str::ulid(),
                'episode_opened_at' => $now,
                'episode_closed_at' => null,
                'armed_at' => $now,
            ])->save();

            return (string) $wallet->company_id;
        });

        if ($armedCompanyId !== null) {
            ProcessAutoRechargeJob::dispatch($armedCompanyId)
                ->onQueue($this->payments->queue())
                ->afterCommit();
        }

        return $armedCompanyId;
    }
}
