<?php

declare(strict_types=1);

namespace App\Services\Billing\Payments\Data;

final readonly class PaymentMethodSetupResult
{
    public function __construct(
        public string $setupId,
        public string $checkoutUrl,
        public string $consentVersion,
    ) {}

    public function toArray(): array
    {
        return [
            'setup_id' => $this->setupId,
            'checkout_url' => $this->checkoutUrl,
            'consent_version' => $this->consentVersion,
        ];
    }
}
