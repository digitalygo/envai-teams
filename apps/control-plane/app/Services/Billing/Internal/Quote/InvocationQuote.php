<?php

declare(strict_types=1);

namespace App\Services\Billing\Internal\Quote;

final readonly class InvocationQuote
{
    public function __construct(
        public string $maximumAmount,
        public int $maxTokens,
        public ?string $promptPricePerMillionTokens,
        public ?string $completionPricePerMillionTokens,
        public ?string $requestPricePerRequest,
        public string $currency = 'EUR',
        public array $unitPrices = [],
        public array $tariff = [],
        public ?array $toolLimits = null,
    ) {}

    public function maxPrice(): array
    {
        if ($this->isTool()
            || $this->promptPricePerMillionTokens === null
            || $this->completionPricePerMillionTokens === null
            || $this->requestPricePerRequest === null) {
            return [];
        }

        return [
            'prompt' => $this->promptPricePerMillionTokens,
            'completion' => $this->completionPricePerMillionTokens,
            'request' => $this->requestPricePerRequest,
        ];
    }

    public function withAmount(string $maximumAmount): self
    {
        return new self(
            $maximumAmount,
            $this->maxTokens,
            $this->promptPricePerMillionTokens,
            $this->completionPricePerMillionTokens,
            $this->requestPricePerRequest,
            $this->currency,
            $this->unitPrices,
            $this->tariff,
            $this->toolLimits,
        );
    }

    public function isTool(): bool
    {
        return $this->unitPrices !== [];
    }
}
