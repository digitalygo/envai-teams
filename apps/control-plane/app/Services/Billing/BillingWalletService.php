<?php

declare(strict_types=1);

namespace App\Services\Billing;

use App\Events\Billing\CompanyPostedBalanceChanged;
use App\Models\BillingTransaction;
use App\Models\BillingWallet;
use App\Models\Company;
use App\Services\Billing\Data\AutoRechargeSnapshot;
use App\Services\Billing\Data\WalletSnapshot;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

final class BillingWalletService
{
    public function __construct(private readonly BillingConfig $config) {}

    public function snapshot(string $companyId, AutoRechargeSnapshot $autoRecharge): WalletSnapshot
    {
        if (! Company::query()->whereKey($companyId)->exists()) {
            throw new BillingException('billing_company_not_found', 404);
        }

        $wallet = BillingWallet::query()->where('company_id', $companyId)->first();
        $balance = $wallet === null ? Money::zero() : Money::fromDecimal((string) $wallet->balance_amount);
        $reserved = $wallet === null ? Money::zero() : Money::fromDecimal((string) $wallet->reserved_amount);

        return new WalletSnapshot(
            $companyId,
            BillingConfig::CURRENCY,
            $balance->toDecimalString(),
            $reserved->toDecimalString(),
            $balance->subtract($reserved)->toDecimalString(),
            $wallet?->revision ?? 0,
            $this->config->enabled(),
            $this->config->paymentsConfigured(),
            $wallet?->stripe_payment_method_id !== null,
            $autoRecharge,
            $wallet?->financial_state ?? BillingWallet::FINANCIAL_STATE_NORMAL,
            $wallet?->financial_state === BillingWallet::FINANCIAL_STATE_REVIEW_REQUIRED
                ? $wallet?->financial_review_reason
                : null,
        );
    }

    public function lockOrCreate(string $companyId): BillingWallet
    {
        if (DB::transactionLevel() === 0) {
            throw new BillingException('billing_transaction_required', 409);
        }

        $existing = BillingWallet::query()
            ->where('company_id', $companyId)
            ->lockForUpdate()
            ->first();

        if ($existing !== null) {
            return $existing;
        }

        if (! Company::query()->whereKey($companyId)->exists()) {
            throw new BillingException('billing_company_not_found', 404);
        }

        $now = now();

        DB::table('billing_wallets')->insertOrIgnore([
            'id' => 'bwal_'.(string) Str::ulid(),
            'company_id' => $companyId,
            'currency' => BillingConfig::CURRENCY,
            'balance_amount' => '0.000000000000',
            'reserved_amount' => '0.000000000000',
            'revision' => 1,
            'created_at' => $now,
            'updated_at' => $now,
        ]);

        return BillingWallet::query()
            ->where('company_id', $companyId)
            ->lockForUpdate()
            ->firstOrFail();
    }

    public function available(BillingWallet $wallet): Money
    {
        return Money::fromDecimal((string) $wallet->balance_amount)
            ->subtract(Money::fromDecimal((string) $wallet->reserved_amount));
    }

    public function apply(BillingWallet $wallet, Money $balanceDelta, Money $reservedDelta): BillingWallet
    {
        $before = Money::fromDecimal((string) $wallet->balance_amount);
        $balance = $before->add($balanceDelta);
        $reserved = Money::fromDecimal((string) $wallet->reserved_amount)->add($reservedDelta);

        if ($reserved->isNegative()) {
            throw new BillingException('billing_wallet_inconsistent', 409);
        }

        $wallet->forceFill([
            'balance_amount' => $balance->toDecimalString(),
            'reserved_amount' => $reserved->toDecimalString(),
            'revision' => $wallet->revision + 1,
        ])->save();

        if (! $balanceDelta->isZero()) {
            event(new CompanyPostedBalanceChanged(
                (string) $wallet->company_id,
                $before->toDecimalString(),
                $balance->toDecimalString(),
                (string) $wallet->revision,
            ));
        }

        return $wallet->refresh();
    }

    public function requireFinancialReview(string $companyId, string $reason): BillingWallet
    {
        if (preg_match('/^[a-z_]{1,80}$/', $reason) !== 1) {
            throw new BillingException('billing_financial_review_reason_invalid', 422);
        }

        return DB::transaction(function () use ($companyId, $reason): BillingWallet {
            $wallet = $this->lockOrCreate($companyId);

            if ((string) $wallet->financial_state !== BillingWallet::FINANCIAL_STATE_REVIEW_REQUIRED) {
                $wallet->forceFill([
                    'financial_state' => BillingWallet::FINANCIAL_STATE_REVIEW_REQUIRED,
                    'financial_review_reason' => $reason,
                ])->save();
            }

            return $wallet->refresh();
        });
    }

    public function clearFinancialReview(string $companyId, string $resolution): BillingWallet
    {
        if (preg_match('/^[a-z0-9_:-]{1,120}$/', $resolution) !== 1) {
            throw new BillingException('billing_financial_review_resolution_invalid', 422);
        }

        return DB::transaction(function () use ($companyId): BillingWallet {
            $wallet = $this->lockOrCreate($companyId);
            $wallet->forceFill([
                'financial_state' => BillingWallet::FINANCIAL_STATE_NORMAL,
                'financial_review_reason' => null,
            ])->save();

            return $wallet->refresh();
        });
    }

    public function requiresFinancialReview(BillingWallet $wallet): bool
    {
        return (string) $wallet->financial_state === BillingWallet::FINANCIAL_STATE_REVIEW_REQUIRED;
    }

    public function postMovement(
        BillingWallet $wallet,
        string $kind,
        Money $amount,
        string $idempotencyKey,
        string $occurredAt,
        ?string $projectId = null,
        ?string $apiKeyId = null,
        ?string $reservationId = null,
        ?string $topupId = null,
        ?string $observationId = null,
        ?Money $sourceAmount = null,
        ?string $sourceCurrency = null,
        ?string $sourceKind = null,
        ?string $sourceId = null,
    ): BillingTransaction {
        $existing = BillingTransaction::query()
            ->where('company_id', $wallet->company_id)
            ->where('idempotency_key', $idempotencyKey)
            ->first();

        if ($existing !== null) {
            return $existing;
        }

        return BillingTransaction::query()->create([
            'company_id' => $wallet->company_id,
            'wallet_id' => $wallet->getKey(),
            'project_id' => $projectId,
            'api_key_id' => $apiKeyId,
            'reservation_id' => $reservationId,
            'billing_topup_id' => $topupId,
            'usage_cost_observation_id' => $observationId,
            'kind' => $kind,
            'currency' => BillingConfig::CURRENCY,
            'amount' => $amount->toDecimalString(),
            'source_amount' => $sourceAmount?->toDecimalString(),
            'source_currency' => $sourceCurrency,
            'source_kind' => $sourceKind,
            'source_id' => $sourceId,
            'idempotency_key' => $idempotencyKey,
            'wallet_revision' => $wallet->revision,
            'occurred_at' => $occurredAt,
        ]);
    }
}
