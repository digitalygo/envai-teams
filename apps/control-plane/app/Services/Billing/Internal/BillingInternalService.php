<?php

declare(strict_types=1);

namespace App\Services\Billing\Internal;

use App\Models\AiInvocation;
use App\Models\BillingReservation;
use App\Models\BillingSpendLimit;
use App\Models\BillingSpendPeriod;
use App\Models\BillingWallet;
use App\Models\Project;
use App\Services\Billing\BillingConfig;
use App\Services\Billing\BillingException;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\Data\NoticeRequest;
use App\Services\Billing\Data\ReservationContext;
use App\Services\Billing\Data\ReservationSnapshot;
use App\Services\Billing\Internal\Quote\InvocationQuote;
use App\Services\Billing\Internal\Quote\InvocationQuoteService;
use App\Services\Billing\Money;
use Illuminate\Support\Facades\DB;

final class BillingInternalService
{
    public function __construct(
        private readonly BillingConfig $config,
        private readonly BillingLedger $ledger,
        private readonly BillingInvocationBinder $binder,
        private readonly InvocationQuoteService $quotes,
    ) {}

    public function checkAdmission(array $data): array
    {
        $this->assertEnabled();
        $context = $this->admissionContext($data);

        try {
            $result = $this->ledger->checkContextAdmission($context);
        } catch (BillingException $exception) {
            if (! $this->isBudgetRefusal($exception)) {
                throw $exception;
            }

            throw $this->withNotice($exception, $context, null);
        }

        if (! $result->allowed) {
            $exception = new BillingException($result->reason ?? 'billing_admission_denied', 402);

            throw $this->withNotice($exception, $context, null);
        }

        return ['allowed' => true];
    }

    public function reserve(array $data): array
    {
        $this->assertEnabled();
        $bound = $this->binder->bind($data);
        $idempotencyKey = 'invocation:'.$bound->invocation->getKey();
        $quoteAmount = null;

        try {
            [$reservation, $quote] = DB::transaction(function () use ($bound, $idempotencyKey, &$quoteAmount): array {
                $invocation = AiInvocation::query()
                    ->whereKey($bound->invocation->getKey())
                    ->lockForUpdate()
                    ->first();

                if ($invocation === null) {
                    throw new BillingException('billing_source_unbound', 409);
                }

                $prior = BillingReservation::query()
                    ->where('company_id', $bound->context->companyId)
                    ->where('idempotency_key', $idempotencyKey)
                    ->first();

                $quote = $prior === null
                    ? $this->quotes->quote($invocation)
                    : $this->quotes->quoteReplay($invocation, (string) $prior->max_amount);
                $quoteAmount = $quote->maximumAmount;

                if ($prior === null) {
                    $this->captureTariff($invocation, $quote);
                }

                return [
                    $this->ledger->reserve(
                        $bound->context,
                        $bound->source,
                        $quote->maximumAmount,
                        $idempotencyKey,
                    ),
                    $quote,
                ];
            });
        } catch (BillingException $exception) {
            if (! $this->isBudgetRefusal($exception)) {
                throw $exception;
            }

            throw $this->withNotice($exception, $bound->context, $quoteAmount);
        }

        $maxPrice = $quote->maxPrice();
        $response = [
            'reservation_id' => $reservation->id,
            'max_amount' => $reservation->maxAmount,
            'currency' => $reservation->currency,
            'max_tokens' => $quote->maxTokens,
            'max_price' => $maxPrice === [] ? (object) [] : $maxPrice,
            'status' => $reservation->status,
        ];

        if ($quote->toolLimits !== null) {
            $response['tool_limits'] = $quote->toolLimits;
        }

        return $response;
    }

    public function settle(string $reservationId, array $data): array
    {
        $reservation = BillingReservation::query()->whereKey($reservationId)->first();

        if ($reservation === null) {
            throw new BillingException('billing_reservation_not_found', 404);
        }

        $this->binder->assertReservationIdentity($reservation, $data);
        $result = $this->ledger->settle(
            $reservationId,
            observationId: $data['observation_id'] ?? null,
        );
        $notices = $result->unknown ? [] : $this->thresholdNotices($result->reservation);

        return [
            'reservation_id' => $reservationId,
            'status' => $result->reservation->status,
            'notices' => $notices,
        ];
    }

    public function release(string $reservationId, array $data): array
    {
        $reservation = BillingReservation::query()->whereKey($reservationId)->first();

        if ($reservation === null) {
            throw new BillingException('billing_reservation_not_found', 404);
        }

        $this->binder->assertReservationIdentity($reservation, $data);
        $released = $this->ledger->release($reservationId, 'provider_not_submitted');

        return [
            'reservation_id' => $released->id,
            'status' => $released->status,
        ];
    }

    public function recordDenial(
        BillingException $exception,
        string $projectId,
        string $apiKeyId,
        ?string $workspaceId,
        ?string $chatId,
        ?string $turnId,
        ?string $maxAmount = null,
    ): BillingException {
        $maxAmount ??= is_string($exception->context['quote_max_amount'] ?? null)
            ? $exception->context['quote_max_amount']
            : null;
        $project = Project::query()->whereKey($projectId)->first();

        if ($project === null) {
            return $exception;
        }

        $context = new ReservationContext(
            (string) $project->company_id,
            $projectId,
            $apiKeyId,
            $workspaceId,
            $chatId,
            $turnId,
            $turnId === null ? 'upload' : 'turn',
            $turnId ?? $projectId,
        );

        return $this->withNotice($exception, $context, $maxAmount);
    }

    private function captureTariff(AiInvocation $invocation, InvocationQuote $quote): void
    {
        if ($quote->tariff === []) {
            return;
        }

        $metadata = is_array($invocation->metadata) ? $invocation->metadata : [];

        if (isset($metadata['billing_tariff'])) {
            return;
        }

        $invocation->forceFill(['metadata' => [...$metadata, 'billing_tariff' => $quote->tariff]])->save();
    }

    private function admissionContext(array $data): ReservationContext
    {
        $project = Project::query()->with('company')->whereKey($data['project_id'])->first();

        if ($project === null || $project->company === null) {
            throw new BillingException('billing_project_not_found', 404);
        }

        return new ReservationContext(
            (string) $project->company_id,
            (string) $project->getKey(),
            $data['api_key_id'],
            $data['workspace_id'],
            $data['chat_id'],
            null,
            'admission',
            'admission',
        );
    }

    private function withNotice(
        BillingException $exception,
        ReservationContext $context,
        ?string $maxAmount,
    ): BillingException {
        if (! $this->isBudgetRefusal($exception)) {
            return $exception;
        }

        $scope = $this->scopeFor($exception->errorCode);
        $type = $scope === 'company' ? 'billing.credit_exhausted' : 'billing.limit_reached';
        $reason = $this->reasonFor($exception->errorCode, $context, $maxAmount);
        $limit = $scope === 'company' ? null : $this->ledger->getLimit(
            $context->projectId,
            $scope === 'api_key' ? $context->apiKeyId : null,
        );
        $wallet = BillingWallet::query()->where('company_id', $context->companyId)->first();
        $revision = (int) ($wallet?->revision ?? 0);
        $publicData = ['scope' => $scope, 'currency' => BillingConfig::CURRENCY];

        if ($limit !== null && $limit->amount !== null) {
            $publicData['amount'] = $limit->amount;
            $publicData['remaining'] = $this->publicRemaining(
                $limit->amount,
                $limit->period?->spent,
                $limit->period?->reserved,
            );
            $publicData['reset_at'] = $limit->period?->endsAt?->toIso8601String();
            $limitQuery = BillingSpendLimit::query()->where('project_id', $context->projectId);
            $limitQuery = $scope === 'api_key'
                ? $limitQuery->where('api_key_id', $context->apiKeyId)
                : $limitQuery->whereNull('api_key_id');
            $revision .= ':'.(string) ($limitQuery->value('revision') ?? 0).':'.($limit->period?->id ?? 'none');
        }

        $notice = $this->ledger->recordNotice(new NoticeRequest(
            $context->companyId,
            $context->projectId,
            $scope === 'api_key' ? $context->apiKeyId : ($scope === 'project' ? null : $context->apiKeyId),
            $context->chatId,
            $context->turnId,
            $type,
            $reason,
            $scope,
            'billing:'.hash('sha256', implode('|', [
                $context->companyId,
                $context->projectId,
                $context->apiKeyId,
                (string) $context->chatId,
                $type,
                $reason,
                (string) $revision,
            ])),
            $publicData,
        ));

        return new BillingException($exception->errorCode, 402, ['notice' => $this->noticePayload($notice->toArray())]);
    }

    private function isBudgetRefusal(BillingException $exception): bool
    {
        return $exception->status === 402
            || ($exception->errorCode === 'billing_financial_review_required' && $exception->status === 403);
    }

    private function scopeFor(string $errorCode): string
    {
        return match ($errorCode) {
            'billing_project_limit_reached' => 'project',
            'billing_api_key_limit_reached' => 'api_key',
            default => 'company',
        };
    }

    private function reasonFor(string $errorCode, ReservationContext $context, ?string $maxAmount): string
    {
        if ($errorCode === 'billing_financial_review_required') {
            return 'financial_review_required';
        }

        if ($errorCode === 'billing_wallet_insufficient') {
            $wallet = BillingWallet::query()->where('company_id', $context->companyId)->first();
            $balance = $wallet === null ? Money::zero() : Money::fromDecimal((string) $wallet->balance_amount);
            $reserved = $wallet === null ? Money::zero() : Money::fromDecimal((string) $wallet->reserved_amount);
            $available = $balance->subtract($reserved);

            if (! $balance->isPositive()) {
                return 'credit_exhausted';
            }

            if (! $available->isPositive()) {
                return 'credit_reserved';
            }

            return $maxAmount !== null && $available->compare(Money::fromDecimal($maxAmount)) < 0
                ? 'credit_insufficient'
                : 'credit_unavailable';
        }

        if (in_array($errorCode, ['billing_project_limit_reached', 'billing_api_key_limit_reached'], true)) {
            $scope = $errorCode === 'billing_api_key_limit_reached' ? 'api_key' : 'project';
            $limit = $this->ledger->getLimit($context->projectId, $scope === 'api_key' ? $context->apiKeyId : null);
            $remaining = $limit->period?->remaining === null
                ? ($limit->amount === null ? null : Money::fromDecimal($limit->amount))
                : Money::fromDecimal($limit->period->remaining);

            if ($remaining !== null && $remaining->isPositive()) {
                return 'limit_insufficient';
            }

            $spent = $limit->period === null ? Money::zero() : Money::fromDecimal($limit->period->spent);
            $reserved = $limit->period === null ? Money::zero() : Money::fromDecimal($limit->period->reserved);
            $amount = $limit->amount === null ? Money::zero() : Money::fromDecimal($limit->amount);

            return $spent->compare($amount) < 0 && $reserved->isPositive() ? 'limit_reserved' : 'limit_reached';
        }

        return $errorCode;
    }

    public function thresholdNotices(ReservationSnapshot $reservation): array
    {
        $notices = [];
        $wallet = BillingWallet::query()->where('company_id', $reservation->companyId)->first();

        if ($wallet !== null && ! Money::fromDecimal((string) $wallet->balance_amount)->isPositive()) {
            $notices[] = $this->persistThresholdNotice(
                $reservation,
                'billing.credit_exhausted',
                'credit_exhausted',
                'company',
                (string) $wallet->revision,
                ['scope' => 'company', 'currency' => BillingConfig::CURRENCY],
            );
        }

        foreach ([['project', $reservation->projectPeriodId], ['api_key', $reservation->apiKeyPeriodId]] as [$scope, $periodId]) {
            if (! is_string($periodId)) {
                continue;
            }

            $period = BillingSpendPeriod::query()->whereKey($periodId)->first();
            $limit = $period === null ? null : BillingSpendLimit::query()->whereKey($period->spend_limit_id)->first();

            if ($period === null || $limit === null || $limit->amount === null) {
                continue;
            }

            $remaining = Money::fromDecimal((string) $limit->amount)
                ->subtract(Money::fromDecimal((string) $period->spent_amount))
                ->subtract(Money::fromDecimal((string) $period->reserved_amount));

            if ($remaining->isPositive()) {
                continue;
            }

            $spent = Money::fromDecimal((string) $period->spent_amount);
            $reserved = Money::fromDecimal((string) $period->reserved_amount);
            $reason = $spent->compare(Money::fromDecimal((string) $limit->amount)) < 0 && $reserved->isPositive()
                ? 'limit_reserved'
                : 'limit_reached';
            $publicData = [
                'scope' => $scope,
                'currency' => BillingConfig::CURRENCY,
                'amount' => Money::fromDecimal((string) $limit->amount)->toDecimalString(),
                'remaining' => $this->publicRemaining(
                    (string) $limit->amount,
                    (string) $period->spent_amount,
                    (string) $period->reserved_amount,
                ),
                'reset_at' => $period->ends_at?->toIso8601String(),
            ];
            $notices[] = $this->persistThresholdNotice(
                $reservation,
                'billing.limit_reached',
                $reason,
                $scope,
                (string) $limit->revision.':'.$periodId,
                $publicData,
            );
        }

        return array_values(array_filter($notices));
    }

    private function persistThresholdNotice(
        ReservationSnapshot $reservation,
        string $type,
        string $reason,
        string $scope,
        string $revision,
        array $publicData,
    ): ?array {
        $notice = $this->ledger->recordNotice(new NoticeRequest(
            $reservation->companyId,
            $reservation->projectId,
            $reservation->apiKeyId,
            $reservation->chatId,
            $reservation->turnId,
            $type,
            $reason,
            $scope,
            'billing:settlement:'.hash('sha256', implode('|', [
                $reservation->id,
                $type,
                $scope,
                $revision,
            ])),
            $publicData,
        ));

        return $this->noticePayload($notice->toArray());
    }

    private function noticePayload(array $notice): array
    {
        $publicData = is_array($notice['public_data'] ?? null) ? $notice['public_data'] : [];
        $payload = [
            'id' => $notice['id'],
            'type' => $notice['type'],
            'reason' => $notice['reason'],
            'scope' => $notice['scope'],
            'currency' => BillingConfig::CURRENCY,
        ];

        if (isset($publicData['reset_at']) && is_string($publicData['reset_at'])) {
            $payload['reset_at'] = $publicData['reset_at'];
        }

        if (in_array($notice['scope'], ['project', 'api_key'], true)) {
            foreach (['amount', 'remaining'] as $key) {
                if (isset($publicData[$key]) && is_string($publicData[$key])) {
                    $payload[$key] = $key === 'remaining'
                        ? $this->nonNegativeDecimal($publicData[$key])
                        : $publicData[$key];
                }
            }
        }

        return $payload;
    }

    private function publicRemaining(?string $amount, ?string $spent, ?string $reserved): ?string
    {
        if ($amount === null) {
            return null;
        }

        $remaining = Money::fromDecimal($amount);

        if ($spent !== null) {
            $remaining = $remaining->subtract(Money::fromDecimal($spent));
        }

        if ($reserved !== null) {
            $remaining = $remaining->subtract(Money::fromDecimal($reserved));
        }

        return $this->nonNegativeDecimal($remaining->toDecimalString());
    }

    private function nonNegativeDecimal(string $amount): string
    {
        $money = Money::fromDecimal($amount);

        return ($money->isNegative() ? Money::zero() : $money)->toDecimalString();
    }

    private function assertEnabled(): void
    {
        if (! $this->config->enabled()) {
            throw new BillingException('billing_service_unavailable', 503);
        }
    }
}
