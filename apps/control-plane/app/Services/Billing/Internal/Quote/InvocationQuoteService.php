<?php

declare(strict_types=1);

namespace App\Services\Billing\Internal\Quote;

use App\Models\AiInvocation;
use App\Models\LlmModel;
use App\Services\Billing\BillingException;
use App\Services\Billing\ModelCatalogCharge;
use App\Services\Billing\ModelCostEstimateService;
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
        private readonly ModelCostEstimateService $estimates,
    ) {}

    public function quote(AiInvocation $invocation): InvocationQuote
    {
        if ($this->tools->supports($invocation)) {
            return $this->tools->quote($invocation);
        }

        $quote = $this->catalogQuote($invocation);
        $model = (string) $invocation->requested_model;
        $metadata = is_array($invocation->metadata) ? $invocation->metadata : [];
        $estimate = ($quote->tariff['source'] ?? null) === ModelCatalogCharge::SOURCE
            ? $this->estimates->p95For($model, ModelCostEstimateService::reasoningEffort($metadata['reasoning_effort'] ?? null))
            : $this->medians->medianFor($model);

        if ($estimate === null) {
            return $quote->withAmount($this->fallbackHold()->toDecimalString());
        }

        $hold = Money::fromDecimal($estimate);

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
        $completionLimit = $model->max_completion_tokens === null
            ? $this->defaultCompletionLimit()
            : $this->positiveInteger($model->max_completion_tokens);

        if ($contextLength === null || $completionLimit === null) {
            throw new BillingException('billing_quote_unavailable', 503);
        }

        $maxTokens = min($completionLimit, $contextLength);
        $tariff = ModelCatalogCharge::snapshot($model);
        $rates = $tariff === [] ? $this->routingRates($model->pricing) : null;

        return new InvocationQuote(
            Money::zero()->toDecimalString(),
            $maxTokens,
            $rates['prompt'] ?? null,
            $rates['completion'] ?? null,
            $rates['request'] ?? null,
            tariff: $tariff,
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

    private function defaultCompletionLimit(): ?int
    {
        return $this->positiveInteger(config('billing.estimation.default_max_completion_tokens', 4096));
    }

    private function positiveInteger(mixed $value): ?int
    {
        if (! is_int($value) && (! is_string($value) || preg_match('/^[1-9][0-9]{0,8}$/D', $value) !== 1)) {
            return null;
        }

        $number = (int) $value;

        return $number > 0 ? $number : null;
    }

    private function routingRates(mixed $pricing): ?array
    {
        if (! is_array($pricing)) {
            return null;
        }

        $prompt = $this->ratePerMillionTokens($this->tokenRate($pricing['prompt'] ?? null));
        $completion = $this->ratePerMillionTokens($this->tokenRate($pricing['completion'] ?? null));
        $request = $this->requestPrice($pricing['request'] ?? null);

        if ($prompt === null || $completion === null || $request === null) {
            return null;
        }

        return ['prompt' => $prompt, 'completion' => $completion, 'request' => $request];
    }

    private function tokenRate(mixed $rawRate): ?BigDecimal
    {
        if (! is_string($rawRate) || preg_match('/^(?:0|[1-9][0-9]{0,17})(?:\.[0-9]{1,12})?$/D', $rawRate) !== 1) {
            return null;
        }

        return BigDecimal::of($rawRate);
    }

    private function ratePerMillionTokens(?BigDecimal $rate): ?string
    {
        if ($rate === null) {
            return null;
        }

        try {
            $amount = $rate
                ->multipliedBy('1000000')
                ->toScale(Money::SCALE, RoundingMode::Unnecessary);

            return Money::fromDecimal((string) $amount)->toDecimalString();
        } catch (\Throwable) {
            return null;
        }
    }

    private function requestPrice(mixed $rawPrice): ?string
    {
        if (! is_string($rawPrice) || preg_match('/^(?:0|[1-9][0-9]{0,17})(?:\.[0-9]{1,12})?$/D', $rawPrice) !== 1) {
            return null;
        }

        return Money::fromDecimal((string) BigDecimal::of($rawPrice)->toScale(Money::SCALE, RoundingMode::Unnecessary))->toDecimalString();
    }
}
