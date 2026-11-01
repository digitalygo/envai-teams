<?php

declare(strict_types=1);

namespace App\Services\Billing\Internal\Quote;

use App\Models\AiInvocation;
use App\Models\LlmModel;
use App\Services\Billing\BillingException;
use App\Services\Billing\ModelCostMedianService;
use App\Services\Billing\Money;
use Brick\Math\BigDecimal;
use Brick\Math\RoundingMode;

final class InvocationQuoteService
{
    private const string MINIMUM_HOLD = '0.000000000001';

    public function __construct(
        private readonly ToolQuoteService $tools,
        private readonly ModelCostMedianService $medians,
    ) {}

    public function quote(AiInvocation $invocation): InvocationQuote
    {
        if ($this->tools->supports($invocation)) {
            return $this->tools->quote($invocation);
        }

        $quote = $this->catalogQuote($invocation);
        $median = $this->medians->medianFor((string) $invocation->requested_model);

        if ($median === null) {
            return $quote->withAmount($this->fallbackHold()->toDecimalString());
        }

        $hold = Money::fromDecimal($median);

        if ($hold->isNegative()) {
            throw new BillingException('billing_quote_unavailable', 503);
        }

        if (! $hold->isPositive()) {
            $hold = Money::fromDecimal(self::MINIMUM_HOLD);
        }

        return $quote->withAmount($hold->toDecimalString());
    }

    public function quoteReplay(AiInvocation $invocation, string $storedMaximumAmount): InvocationQuote
    {
        $quote = $this->tools->supports($invocation)
            ? $this->tools->quote($invocation)
            : $this->catalogQuote($invocation);

        return $quote->withAmount(Money::fromDecimal($storedMaximumAmount)->toDecimalString());
    }

    private function catalogQuote(AiInvocation $invocation): InvocationQuote
    {
        $model = LlmModel::query()->whereKey($invocation->requested_model)->first();

        if ($model === null || ! $model->isAvailable()) {
            throw new BillingException('billing_quote_unavailable', 503);
        }

        $contextLength = $this->positiveInteger($model->context_length);
        $completionLimit = $this->positiveInteger($model->max_completion_tokens);
        $pricing = $model->pricing;

        if ($contextLength === null || $completionLimit === null || ! is_array($pricing)) {
            throw new BillingException('billing_quote_unavailable', 503);
        }

        $maxTokens = min($completionLimit, $contextLength);

        if ($maxTokens < 1) {
            throw new BillingException('billing_quote_unavailable', 503);
        }

        $promptRate = $this->tokenRate($pricing['prompt'] ?? null);
        $completionRate = $this->tokenRate($pricing['completion'] ?? null);
        $requestCost = $this->requestPrice($pricing['request'] ?? '0');

        return new InvocationQuote(
            Money::zero()->toDecimalString(),
            $maxTokens,
            $this->ratePerMillionTokens($promptRate),
            $this->ratePerMillionTokens($completionRate),
            $requestCost->toDecimalString(),
        );
    }

    private function fallbackHold(): Money
    {
        $configured = config('billing.estimation.fallback_hold', '1.000000000000');

        if (! is_string($configured) || $configured === '') {
            throw new BillingException('billing_quote_unavailable', 503);
        }

        $fallback = Money::fromDecimal($configured);

        if (! $fallback->isPositive()) {
            throw new BillingException('billing_quote_unavailable', 503);
        }

        return $fallback;
    }

    private function positiveInteger(mixed $value): ?int
    {
        if (! is_int($value) && (! is_string($value) || preg_match('/^[1-9][0-9]{0,8}$/D', $value) !== 1)) {
            return null;
        }

        $number = (int) $value;

        return $number > 0 ? $number : null;
    }

    private function tokenRate(mixed $rawRate): BigDecimal
    {
        if (! is_string($rawRate) || preg_match('/^(?:0|[1-9][0-9]{0,17})(?:\.[0-9]{1,12})?$/D', $rawRate) !== 1) {
            throw new BillingException('billing_quote_unavailable', 503);
        }

        try {
            return BigDecimal::of($rawRate);
        } catch (\Throwable) {
            throw new BillingException('billing_quote_unavailable', 503);
        }
    }

    private function ratePerMillionTokens(BigDecimal $rate): string
    {
        try {
            $amount = $rate
                ->multipliedBy('1000000')
                ->toScale(Money::SCALE, RoundingMode::Unnecessary);

            return Money::fromDecimal((string) $amount)->toDecimalString();
        } catch (\Throwable) {
            throw new BillingException('billing_quote_unavailable', 503);
        }
    }

    private function requestPrice(mixed $rawPrice): Money
    {
        if (! is_string($rawPrice) || preg_match('/^(?:0|[1-9][0-9]{0,17})(?:\.[0-9]{1,12})?$/D', $rawPrice) !== 1) {
            throw new BillingException('billing_quote_unavailable', 503);
        }

        try {
            return Money::fromDecimal((string) BigDecimal::of($rawPrice)->toScale(Money::SCALE, RoundingMode::Unnecessary));
        } catch (\Throwable) {
            throw new BillingException('billing_quote_unavailable', 503);
        }
    }
}
