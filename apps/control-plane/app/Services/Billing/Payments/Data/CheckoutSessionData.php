<?php

declare(strict_types=1);

namespace App\Services\Billing\Payments\Data;

use App\Services\Billing\Payments\StripePayload;

final readonly class CheckoutSessionData
{
    public function __construct(
        public string $id,
        public string $mode,
        public string $status,
        public string $paymentStatus,
        public ?string $customerId,
        public ?string $paymentIntentId,
        public ?string $setupIntentId,
        public int $amountSubtotal,
        public int $amountTotal,
        public int $amountTax,
        public string $currency,
        public bool $livemode,
        public array $metadata,
        public ?string $url,
        public ?string $clientReferenceId,
    ) {}

    public static function fromArray(array $session): self
    {
        $totalDetails = StripePayload::array($session, 'total_details');
        $amountTotal = StripePayload::int($session, 'amount_total') ?? 0;
        $amountTax = StripePayload::int($totalDetails, 'amount_tax') ?? 0;
        $amountSubtotal = StripePayload::int($session, 'amount_subtotal');

        return new self(
            (string) ($session['id'] ?? ''),
            (string) ($session['mode'] ?? ''),
            (string) ($session['status'] ?? ''),
            (string) ($session['payment_status'] ?? ''),
            StripePayload::id($session['customer'] ?? null),
            StripePayload::id($session['payment_intent'] ?? null),
            StripePayload::id($session['setup_intent'] ?? null),
            $amountSubtotal ?? max(0, $amountTotal - $amountTax),
            $amountTotal,
            $amountTax,
            strtoupper((string) ($session['currency'] ?? '')),
            StripePayload::bool($session, 'livemode'),
            StripePayload::metadata($session),
            StripePayload::string($session, 'url'),
            StripePayload::string($session, 'client_reference_id'),
        );
    }
}
