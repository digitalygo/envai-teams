<?php

declare(strict_types=1);

namespace App\Services\Billing\Internal\Quote;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\GeneratedImageData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Exceptions\UnknownModelException;
use App\Services\AI\Routing\RoutingCandidateData;
use App\Services\AI\Routing\RoutingDecisionData;
use App\Services\Billing\BillingConfig;
use App\Services\Billing\BillingException;
use App\Services\Billing\Money;

final class ImageGenerationQuoteService
{
    private const string MINIMUM_HOLD = '0.000000000001';

    private const array PRICED_SOURCES = ['calculated', 'openai_direct'];

    public function __construct(private readonly BillingConfig $config) {}

    public function quote(
        ImageGenerationRequestRecord $record,
        ImageGenerationRequestData $request,
        RoutingDecisionData $decision,
    ): MediaGenerationQuote {
        $candidates = [[$decision->modelDriverClass, $decision->concreteModel]];

        foreach ($decision->fallbackChain as $candidate) {
            if ($candidate instanceof RoutingCandidateData) {
                $candidates[] = [$candidate->modelDriverClass, $candidate->concreteModel];
            }
        }

        $candidatePrices = [];

        foreach ($candidates as [$modelClass, $modelCode]) {
            try {
                $driver = app($modelClass);
                $normalized = $driver->normalizeRequest($request);
                $quoteRecord = clone $record;
                $quoteRecord->model = $modelCode;
                $quoteRecord->effective_payload = $normalized->toArray();
                $price = $driver->calculatePrice(
                    $quoteRecord,
                    new ImageGenerationResponseData(
                        $modelCode,
                        $driver::provider(),
                        '',
                        [new GeneratedImageData(null, null, null, null)],
                    ),
                );
            } catch (UnknownModelException) {
                throw new BillingException('billing_quote_unavailable', 503);
            } catch (BillingException $exception) {
                throw $exception;
            } catch (\Throwable) {
                throw new BillingException('billing_quote_unavailable', 503);
            }

            if ($price === null
                || ! in_array($price->source, self::PRICED_SOURCES, true)
                || $price->amountMicros < 0
                || ! $this->config->supportsProviderCostCurrency($price->currency)) {
                throw new BillingException('billing_quote_unavailable', 503);
            }

            $candidatePrices[] = Money::fromMicros($price->amountMicros);
        }

        if ($candidatePrices === []) {
            throw new BillingException('billing_quote_unavailable', 503);
        }

        $first = $candidatePrices[0];
        $fallback = Money::zero();

        foreach (array_slice($candidatePrices, 1) as $price) {
            if ($price->compare($fallback) > 0) {
                $fallback = $price;
            }
        }

        $maximum = $first->add($fallback);

        if (! $maximum->isPositive()) {
            $maximum = Money::fromDecimal(self::MINIMUM_HOLD);
        }

        return new MediaGenerationQuote(
            $maximum->toDecimalString(),
            BillingConfig::CURRENCY,
            array_map(fn (Money $price): string => $price->toDecimalString(), $candidatePrices),
        );
    }
}
