<?php

declare(strict_types=1);

namespace App\Services\Billing\Data;

final readonly class AutoRechargeSnapshot
{
    public function __construct(
        public bool $enabled,
        public string $amount,
        public string $threshold,
        public string $state,
        public ?string $consentVersion,
        public int $configVersion,
        public ?string $episodeId,
        public bool $armed,
    ) {}

    public function toArray(): array
    {
        return [
            'enabled' => $this->enabled,
            'amount' => $this->amount,
            'threshold' => $this->threshold,
            'state' => $this->state,
            'consent_version' => $this->consentVersion,
        ];
    }
}
