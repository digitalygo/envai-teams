<?php

declare(strict_types=1);

namespace App\Services\Billing;

use App\Models\ApiKey;
use App\Models\BillingSpendLimit;
use App\Models\BillingSpendPeriod;
use App\Models\Project;
use App\Models\User;
use App\Services\Billing\Data\ResetSchedule;
use App\Services\Billing\Data\SpendLimitSnapshot;
use App\Services\Billing\Data\SpendPeriodSnapshot;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

final class SpendLimitService
{
    public function __construct(
        private readonly BillingConfig $config,
        private readonly FinancialPolicy $policy,
        private readonly SpendPeriodCalculator $calculator,
    ) {}

    public function snapshot(string $projectId, ?string $apiKeyId, ?User $viewer): SpendLimitSnapshot
    {
        $project = $this->project($projectId);
        $apiKey = $apiKeyId === null ? null : $this->apiKey($projectId, $apiKeyId);

        if ($viewer !== null) {
            $visible = $apiKey === null
                ? $this->policy->canViewProjectLimit($viewer, $project)
                : $this->policy->canViewApiKeyLimit($viewer, $apiKey);

            if (! $visible) {
                throw new BillingException('billing_limit_forbidden', 403);
            }
        }

        $limit = $this->find($projectId, $apiKeyId);
        $canManage = $viewer !== null && ($apiKey === null
            ? $this->policy->canViewProjectLimit($viewer, $project) && $this->managesProject($viewer, $project)
            : $this->policy->canViewApiKeyLimit($viewer, $apiKey) && $this->managesApiKey($viewer, $apiKey));

        if ($limit === null || $limit->amount === null) {
            return new SpendLimitSnapshot(
                (string) $project->company_id,
                $projectId,
                $apiKeyId,
                null,
                null,
                null,
                $canManage,
            );
        }

        $period = $this->currentStoredPeriod($limit);
        $snapshot = $period === null
            ? $this->ephemeralPeriodSnapshot($limit)
            : $this->periodSnapshot($limit, $period);

        return new SpendLimitSnapshot(
            (string) $limit->company_id,
            $projectId,
            $apiKeyId,
            Money::fromDecimal((string) $limit->amount)->toDecimalString(),
            $this->resetFromModel($limit),
            $snapshot,
            $canManage,
        );
    }

    public function setLimit(
        string $projectId,
        ?string $apiKeyId,
        ?string $amount,
        ?ResetSchedule $reset,
        User $actor,
    ): SpendLimitSnapshot {
        $this->config->assertEnabled();
        $project = $this->project($projectId);
        $apiKey = $apiKeyId === null ? null : $this->apiKey($projectId, $apiKeyId);

        if ($apiKey === null) {
            $this->policy->assertCanManageProjectLimit($actor, $project);
        } else {
            $this->policy->assertCanManageApiKeyLimit($actor, $apiKey);
        }

        $newAmount = $amount === null ? null : Money::fromDecimal($amount);

        if ($newAmount !== null && $newAmount->isNegative()) {
            throw new BillingException('billing_limit_invalid', 422);
        }

        if ($newAmount === null && $reset !== null) {
            throw new BillingException('billing_limit_invalid', 422);
        }

        if ($reset !== null && CarbonImmutable::instance($reset->anchorAt)->greaterThan(CarbonImmutable::now('UTC'))) {
            throw new BillingException('billing_limit_invalid', 422);
        }

        return DB::transaction(function () use ($project, $apiKey, $newAmount, $reset, $actor): SpendLimitSnapshot {
            $now = CarbonImmutable::now('UTC');
            $limit = $this->lockOrCreate($project, $apiKey, $actor);
            $previousAmount = $limit->amount === null ? null : Money::fromDecimal((string) $limit->amount);
            $previousReset = $this->resetFromModel($limit);
            $wasActive = $previousAmount !== null;

            if ($newAmount === null) {
                if ($wasActive) {
                    $this->closeCurrentPeriod($limit, $now);
                }

                $limit->forceFill([
                    'amount' => null,
                    'reset_unit' => null,
                    'reset_every' => null,
                    'reset_anchor_at' => null,
                    'reset_timezone' => null,
                    'activated_at' => null,
                    'deactivated_at' => $now,
                    'revision' => $limit->revision + 1,
                    'updated_by_user_id' => $actor->getKey(),
                ])->save();

                return $this->snapshot($limit->project_id, $limit->api_key_id, $actor);
            }

            $resetChanged = ! $reset?->equals($previousReset) && ! ($reset === null && $previousReset === null);

            $limit->forceFill([
                'amount' => $newAmount->toDecimalString(),
                'reset_unit' => $reset?->unit,
                'reset_every' => $reset?->every,
                'reset_anchor_at' => $reset?->anchorAt,
                'reset_timezone' => $reset?->timezone,
                'activated_at' => $wasActive ? $limit->activated_at : $now,
                'deactivated_at' => null,
                'revision' => $limit->revision + 1,
                'updated_by_user_id' => $actor->getKey(),
            ])->save();

            if (! $wasActive) {
                $this->createActivationPeriod($limit, $now);
            } elseif ($resetChanged) {
                $this->reconfigureCurrentPeriod($limit, $now);
            } elseif ($this->currentStoredPeriod($limit) === null) {
                $this->createActivationPeriod($limit, $now);
            }

            return $this->snapshot($limit->project_id, $limit->api_key_id, $actor);
        });
    }

    public function lockLimit(string $projectId, ?string $apiKeyId): ?BillingSpendLimit
    {
        $query = BillingSpendLimit::query()->where('project_id', $projectId);

        if ($apiKeyId === null) {
            $query->whereNull('api_key_id');
        } else {
            $query->where('api_key_id', $apiKeyId);
        }

        return $query->lockForUpdate()->first();
    }

    public function reservationPeriod(BillingSpendLimit $limit, CarbonImmutable $at): ?BillingSpendPeriod
    {
        if ($limit->amount === null) {
            return null;
        }

        $period = $this->currentStoredPeriod($limit, $at);

        if ($period !== null) {
            return $period;
        }

        $reset = $this->resetFromModel($limit);
        $bounds = $reset === null
            ? [CarbonImmutable::instance($limit->activated_at ?? $at)->utc(), null]
            : $this->calculator->bounds($reset, $at);
        $activation = CarbonImmutable::instance($limit->activated_at ?? $at);
        $start = $bounds[0]->greaterThan($activation) ? $bounds[0] : $activation->utc();

        return $this->createPeriod($limit, $start, $bounds[1], $at);
    }

    public function remaining(string $projectId, ?string $apiKeyId): ?Money
    {
        $limit = $this->find($projectId, $apiKeyId);

        if ($limit === null || $limit->amount === null) {
            return null;
        }

        $period = $this->currentStoredPeriod($limit);

        if ($period === null) {
            return Money::fromDecimal((string) $limit->amount);
        }

        return Money::fromDecimal((string) $limit->amount)
            ->subtract(Money::fromDecimal((string) $period->spent_amount))
            ->subtract(Money::fromDecimal((string) $period->reserved_amount));
    }

    public function assertCapacity(
        BillingSpendLimit $limit,
        BillingSpendPeriod $period,
        Money $amount,
        string $scope,
    ): void {
        if ($limit->amount === null) {
            return;
        }

        $limitAmount = Money::fromDecimal((string) $limit->amount);
        $remaining = $limitAmount
            ->subtract(Money::fromDecimal((string) $period->spent_amount))
            ->subtract(Money::fromDecimal((string) $period->reserved_amount));

        if ($amount->compare($remaining) > 0) {
            throw new BillingException(
                $scope === 'api_key' ? 'billing_api_key_limit_reached' : 'billing_project_limit_reached',
                402,
            );
        }
    }

    public function assertPositiveCapacity(
        BillingSpendLimit $limit,
        BillingSpendPeriod $period,
        string $scope,
    ): void {
        if ($limit->amount === null) {
            return;
        }

        $remaining = Money::fromDecimal((string) $limit->amount)
            ->subtract(Money::fromDecimal((string) $period->spent_amount))
            ->subtract(Money::fromDecimal((string) $period->reserved_amount));

        if (! $remaining->isPositive()) {
            throw new BillingException(
                $scope === 'api_key' ? 'billing_api_key_limit_reached' : 'billing_project_limit_reached',
                402,
            );
        }
    }

    public function hold(BillingSpendPeriod $period, Money $amount): void
    {
        $reserved = Money::fromDecimal((string) $period->reserved_amount)->add($amount);

        $period->forceFill(['reserved_amount' => $reserved->toDecimalString()])->save();
    }

    public function releaseHold(BillingSpendPeriod $period, Money $amount): void
    {
        $reserved = Money::fromDecimal((string) $period->reserved_amount)->subtract($amount);

        if ($reserved->isNegative()) {
            throw new BillingException('billing_spend_period_inconsistent', 409);
        }

        $period->forceFill(['reserved_amount' => $reserved->toDecimalString()])->save();
    }

    public function addSpent(BillingSpendPeriod $period, Money $delta): void
    {
        $spent = Money::fromDecimal((string) $period->spent_amount)->add($delta);

        if ($spent->isNegative()) {
            throw new BillingException('billing_spend_period_inconsistent', 409);
        }

        $period->forceFill(['spent_amount' => $spent->toDecimalString()])->save();
    }

    public function periodSnapshot(BillingSpendLimit $limit, BillingSpendPeriod $period): SpendPeriodSnapshot
    {
        $amount = $limit->amount === null ? null : Money::fromDecimal((string) $limit->amount);
        $spent = Money::fromDecimal((string) $period->spent_amount);
        $reserved = Money::fromDecimal((string) $period->reserved_amount);
        $remaining = $amount?->subtract($spent)->subtract($reserved);

        return new SpendPeriodSnapshot(
            (string) $period->getKey(),
            CarbonImmutable::instance($period->starts_at)->utc(),
            $period->ends_at === null ? null : CarbonImmutable::instance($period->ends_at)->utc(),
            $spent->toDecimalString(),
            $reserved->toDecimalString(),
            $remaining?->toDecimalString(),
            (int) $period->reset_version,
        );
    }

    private function ephemeralPeriodSnapshot(BillingSpendLimit $limit): SpendPeriodSnapshot
    {
        $now = CarbonImmutable::now('UTC');
        $reset = $this->resetFromModel($limit);
        $activation = CarbonImmutable::instance($limit->activated_at ?? $now);

        if ($reset === null) {
            $start = $activation->utc();
            $end = null;
        } else {
            [$boundsStart, $boundsEnd] = $this->calculator->bounds($reset, $now);
            $start = $boundsStart->greaterThan($activation) ? $boundsStart : $activation->utc();
            $end = $boundsEnd;
        }

        return new SpendPeriodSnapshot(
            null,
            $start,
            $end,
            Money::zero()->toDecimalString(),
            Money::zero()->toDecimalString(),
            $limit->amount === null ? null : Money::fromDecimal((string) $limit->amount)->toDecimalString(),
            (int) $limit->revision,
        );
    }

    private function closeCurrentPeriod(BillingSpendLimit $limit, CarbonImmutable $now): void
    {
        $period = $this->currentStoredPeriod($limit, $now);

        if ($period === null) {
            return;
        }

        $minimumEnd = CarbonImmutable::instance($period->starts_at)->addSecond();
        $endsAt = $now->greaterThan($minimumEnd) ? $now : $minimumEnd;

        if ($period->ends_at === null || CarbonImmutable::instance($period->ends_at)->greaterThan($endsAt)) {
            $period->forceFill(['ends_at' => $endsAt])->save();
        }
    }

    private function createActivationPeriod(BillingSpendLimit $limit, CarbonImmutable $now): BillingSpendPeriod
    {
        $reset = $this->resetFromModel($limit);
        $end = $reset === null ? null : $this->calculator->nextBoundary($reset, $now);

        return $this->createPeriod($limit, $now, $end, $now);
    }

    private function reconfigureCurrentPeriod(BillingSpendLimit $limit, CarbonImmutable $now): void
    {
        $period = $this->currentStoredPeriod($limit, $now);

        if ($period === null) {
            $this->createActivationPeriod($limit, $now);

            return;
        }

        $reset = $this->resetFromModel($limit);
        $end = $reset === null ? null : $this->calculator->nextBoundary($reset, $now);

        $period->forceFill([
            'ends_at' => $end,
            'reset_version' => $limit->revision,
        ])->save();
    }

    private function createPeriod(
        BillingSpendLimit $limit,
        CarbonImmutable $start,
        ?CarbonImmutable $end,
        CarbonImmutable $at,
    ): BillingSpendPeriod {
        $now = now();

        DB::table('billing_spend_periods')->insertOrIgnore([
            'id' => 'bsp_'.(string) Str::ulid(),
            'spend_limit_id' => $limit->getKey(),
            'project_id' => $limit->project_id,
            'api_key_id' => $limit->api_key_id,
            'currency' => BillingConfig::CURRENCY,
            'starts_at' => $start,
            'ends_at' => $end,
            'spent_amount' => '0.000000000000',
            'reserved_amount' => '0.000000000000',
            'reset_version' => $limit->revision,
            'created_at' => $now,
            'updated_at' => $now,
        ]);

        $period = BillingSpendPeriod::query()
            ->where('spend_limit_id', $limit->getKey())
            ->where('starts_at', $start)
            ->lockForUpdate()
            ->firstOrFail();

        if ($period->ends_at !== null && CarbonImmutable::instance($period->ends_at)->lessThanOrEqualTo($at)) {
            $fallbackStart = $at->greaterThan($start) ? $at : $start->addSecond();

            DB::table('billing_spend_periods')->insertOrIgnore([
                'id' => 'bsp_'.(string) Str::ulid(),
                'spend_limit_id' => $limit->getKey(),
                'project_id' => $limit->project_id,
                'api_key_id' => $limit->api_key_id,
                'currency' => BillingConfig::CURRENCY,
                'starts_at' => $fallbackStart,
                'ends_at' => $end,
                'spent_amount' => '0.000000000000',
                'reserved_amount' => '0.000000000000',
                'reset_version' => $limit->revision,
                'created_at' => $now,
                'updated_at' => $now,
            ]);

            return BillingSpendPeriod::query()
                ->where('spend_limit_id', $limit->getKey())
                ->where('starts_at', $fallbackStart)
                ->lockForUpdate()
                ->firstOrFail();
        }

        return $period;
    }

    private function currentStoredPeriod(
        BillingSpendLimit $limit,
        ?CarbonImmutable $at = null,
    ): ?BillingSpendPeriod {
        $at ??= CarbonImmutable::now('UTC');

        return BillingSpendPeriod::query()
            ->where('spend_limit_id', $limit->getKey())
            ->where('starts_at', '<=', $at)
            ->where(function ($query) use ($at): void {
                $query->whereNull('ends_at')->orWhere('ends_at', '>', $at);
            })
            ->orderByDesc('starts_at')
            ->lockForUpdate()
            ->first();
    }

    private function lockOrCreate(Project $project, ?ApiKey $apiKey, User $actor): BillingSpendLimit
    {
        $query = BillingSpendLimit::query()->where('project_id', $project->getKey());

        if ($apiKey === null) {
            $query->whereNull('api_key_id');
        } else {
            $query->where('api_key_id', $apiKey->getKey());
        }

        $existing = $query->lockForUpdate()->first();

        if ($existing !== null) {
            return $existing;
        }

        $now = now();

        DB::table('billing_spend_limits')->insertOrIgnore([
            'id' => 'bsl_'.(string) Str::ulid(),
            'company_id' => $project->company_id,
            'project_id' => $project->getKey(),
            'api_key_id' => $apiKey?->getKey(),
            'amount' => null,
            'reset_unit' => null,
            'reset_every' => null,
            'reset_anchor_at' => null,
            'reset_timezone' => null,
            'activated_at' => null,
            'deactivated_at' => null,
            'revision' => 1,
            'created_by_user_id' => $actor->getKey(),
            'updated_by_user_id' => $actor->getKey(),
            'created_at' => $now,
            'updated_at' => $now,
        ]);

        return $this->lockLimit($project->getKey(), $apiKey?->getKey()) ?? throw new BillingException('billing_limit_invalid', 409);
    }

    private function find(string $projectId, ?string $apiKeyId): ?BillingSpendLimit
    {
        $query = BillingSpendLimit::query()->where('project_id', $projectId);

        if ($apiKeyId === null) {
            $query->whereNull('api_key_id');
        } else {
            $query->where('api_key_id', $apiKeyId);
        }

        return $query->first();
    }

    private function project(string $projectId): Project
    {
        $project = Project::query()->with('company')->whereKey($projectId)->first();

        if ($project === null || $project->company === null) {
            throw new BillingException('billing_project_not_found', 404);
        }

        return $project;
    }

    private function apiKey(string $projectId, string $apiKeyId): ApiKey
    {
        $apiKey = ApiKey::query()
            ->whereKey($apiKeyId)
            ->where('project_id', $projectId)
            ->first();

        if ($apiKey === null) {
            throw new BillingException('billing_api_key_not_found', 404);
        }

        return $apiKey;
    }

    private function resetFromModel(BillingSpendLimit $limit): ?ResetSchedule
    {
        if ($limit->reset_unit === null || $limit->reset_every === null || $limit->reset_anchor_at === null || $limit->reset_timezone === null) {
            return null;
        }

        return new ResetSchedule(
            (string) $limit->reset_unit,
            (int) $limit->reset_every,
            $limit->reset_anchor_at,
            (string) $limit->reset_timezone,
        );
    }

    private function managesProject(User $user, Project $project): bool
    {
        $company = $project->company;

        return $company !== null && $this->policy->canViewWallet($user, $company);
    }

    private function managesApiKey(User $user, ApiKey $apiKey): bool
    {
        $project = $apiKey->project;

        return $project !== null && $this->managesProject($user, $project);
    }
}
