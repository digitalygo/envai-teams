<?php

declare(strict_types=1);

namespace App\Services\Billing\Payments\Data;

use App\Services\Billing\Payments\StripePayload;

final readonly class SetupIntentData
{
    public function __construct(
        public string $id,
        public string $status,
        public ?string $customerId,
        public ?string $paymentMethodId,
        public bool $livemode,
        public array $metadata,
    ) {}

    public static function fromArray(array $intent): self
    {
        return new self(
            (string) ($intent['id'] ?? ''),
            (string) ($intent['status'] ?? ''),
            StripePayload::id($intent['customer'] ?? null),
            StripePayload::id($intent['payment_method'] ?? null),
            StripePayload::bool($intent, 'livemode'),
            StripePayload::metadata($intent),
        );
    }
}
