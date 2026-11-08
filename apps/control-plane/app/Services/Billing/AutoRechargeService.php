<?php

declare(strict_types=1);

namespace App\Services\Billing;

use App\Models\BillingAutoRechargeSetting;
use App\Models\Company;
use App\Models\User;
use App\Services\Billing\Data\AutoRechargeSnapshot;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

final class AutoRechargeService
{
    public function __construct(
        private readonly BillingConfig $config,
        private readonly BillingWalletService $wallets,
        private readonly FinancialPolicy $policy,
    ) {}

    public function snapshot(string $companyId): AutoRechargeSnapshot
    {
        $setting = BillingAutoRechargeSetting::query()->where('company_id', $companyId)->first();
        $amount = $setting === null
            ? $this->config->defaultAutoRechargeAmount()
            : Money::fromDecimal((string) $setting->amount);
        $threshold = $setting === null
            ? $this->config->defaultAutoRechargeThreshold()
            : Money::fromDecimal((string) $setting->threshold);

        return new AutoRechargeSnapshot(
            $setting?->enabled === true,
            $amount->toDecimalString(),
            $threshold->toDecimalString(),
            $setting?->state ?? BillingAutoRechargeSetting::STATE_DISABLED,
            $setting?->consent_version,
            (int) ($setting?->config_version ?? 0),
            $setting?->episode_id,
            $setting?->armed === true,
        );
    }

    public function update(
        string $companyId,
        bool $enabled,
        ?string $amount,
        ?string $threshold,
        ?string $consentVersion,
        User $actor,
    ): AutoRechargeSnapshot {
        $this->config->assertEnabled();
        $company = Company::query()->whereKey($companyId)->first();

        if ($company === null) {
            throw new BillingException('billing_company_not_found', 404);
        }

        $this->policy->assertCanManageWallet($actor, $company);

        $setting = BillingAutoRechargeSetting::query()->where('company_id', $companyId)->first();
        $amountMoney = $amount === null
            ? ($setting === null ? $this->config->defaultAutoRechargeAmount() : Money::fromDecimal((string) $setting->amount))
            : Money::fromDecimal($amount);
        $thresholdMoney = $threshold === null
            ? ($setting === null ? $this->config->defaultAutoRechargeThreshold() : Money::fromDecimal((string) $setting->threshold))
            : Money::fromDecimal($threshold);

        if ($amountMoney->compare($this->config->minimumAutoRechargeAmount()) < 0
            || $thresholdMoney->compare($this->config->minimumAutoRechargeThreshold()) < 0) {
            throw new BillingException('billing_auto_recharge_invalid', 422);
        }

        $amountMoney->toMinorUnits($this->config->minorUnitScale());
        $thresholdMoney->toMinorUnits($this->config->minorUnitScale());

        if ($enabled && ($consentVersion === null || trim($consentVersion) === '')) {
            throw new BillingException('billing_auto_recharge_consent_required', 422);
        }

        return DB::transaction(function () use ($companyId, $enabled, $amountMoney, $thresholdMoney, $consentVersion, $actor): AutoRechargeSnapshot {
            $wallet = $this->wallets->lockOrCreate($companyId);
            $setting = $this->lockOrCreateSetting($companyId);
            $now = CarbonImmutable::now('UTC');
            $postedBalance = Money::fromDecimal((string) $wallet->balance_amount);
            $belowThreshold = $postedBalance->compare($thresholdMoney) < 0;

            $state = $setting->state;
            $armed = $setting->armed;
            $episodeId = $setting->episode_id;
            $episodeOpenedAt = $setting->episode_opened_at;
            $episodeClosedAt = $setting->episode_closed_at;
            $armedAt = $setting->armed_at;

            if (! $enabled) {
                $state = BillingAutoRechargeSetting::STATE_DISABLED;
                $armed = false;
                $episodeClosedAt = $episodeClosedAt ?? $now;
            } elseif (! in_array($state, [BillingAutoRechargeSetting::STATE_SUBMITTING, BillingAutoRechargeSetting::STATE_PENDING, BillingAutoRechargeSetting::STATE_UNKNOWN], true)) {
                if ($belowThreshold) {
                    $state = BillingAutoRechargeSetting::STATE_ARMED;
                    $armed = true;
                    $episodeId = $episodeId ?? 'arep_'.(string) Str::ulid();
                    $episodeOpenedAt = $episodeOpenedAt ?? $now;
                    $episodeClosedAt = null;
                    $armedAt = $armedAt ?? $now;
                } else {
                    $state = BillingAutoRechargeSetting::STATE_IDLE;
                    $armed = false;
                }
            }

            $setting->forceFill([
                'enabled' => $enabled,
                'amount' => $amountMoney->toDecimalString(),
                'threshold' => $thresholdMoney->toDecimalString(),
                'state' => $state,
                'armed' => $armed,
                'episode_id' => $episodeId,
                'episode_opened_at' => $episodeOpenedAt,
                'episode_closed_at' => $episodeClosedAt,
                'armed_at' => $armedAt,
                'config_version' => $setting->config_version + 1,
                'consent_version' => $consentVersion ?? $setting->consent_version,
                'consent_at' => $consentVersion === null ? $setting->consent_at : $now,
                'updated_by_user_id' => $actor->getKey(),
            ])->save();

            return $this->snapshot($companyId);
        });
    }

    private function lockOrCreateSetting(string $companyId): BillingAutoRechargeSetting
    {
        $now = now();

        DB::table('billing_auto_recharge_settings')->insertOrIgnore([
            'id' => 'bar_'.(string) Str::ulid(),
            'company_id' => $companyId,
            'enabled' => false,
            'amount' => $this->config->defaultAutoRechargeAmount()->toDecimalString(),
            'threshold' => $this->config->defaultAutoRechargeThreshold()->toDecimalString(),
            'state' => BillingAutoRechargeSetting::STATE_DISABLED,
            'armed' => false,
            'config_version' => 1,
            'created_at' => $now,
            'updated_at' => $now,
        ]);

        return BillingAutoRechargeSetting::query()
            ->where('company_id', $companyId)
            ->lockForUpdate()
            ->firstOrFail();
    }
}
