<?php

declare(strict_types=1);

namespace App\Services\Billing\Payments\Data;

use App\Services\Billing\Payments\StripePayload;

final readonly class PaymentIntentData
{
    public function __construct(
        public string $id,
        public string $status,
        public int $amount,
        public int $amountReceived,
        public int $amountTax,
        public string $currency,
        public ?string $customerId,
        public ?string $paymentMethodId,
        public ?string $latestChargeId,
        public bool $livemode,
        public array $metadata,
    ) {}

    public static function fromArray(array $intent): self
    {
        $totalDetails = StripePayload::array($intent, 'total_details');

        return new self(
            (string) ($intent['id'] ?? ''),
            (string) ($intent['status'] ?? ''),
            StripePayload::int($intent, 'amount') ?? 0,
            StripePayload::int($intent, 'amount_received') ?? 0,
            StripePayload::int($totalDetails, 'amount_tax') ?? 0,
            strtoupper((string) ($intent['currency'] ?? '')),
            StripePayload::id($intent['customer'] ?? null),
            StripePayload::id($intent['payment_method'] ?? null),
            StripePayload::id($intent['latest_charge'] ?? null),
            StripePayload::bool($intent, 'livemode'),
            StripePayload::metadata($intent),
        );
    }

    public function subtotalMinor(): int
    {
        return max(0, $this->amount - $this->amountTax);
    }
}
