<?php

declare(strict_types=1);

namespace App\Services\Billing\Payments\Data;

final readonly class WebhookEventData
{
    public function __construct(
        public string $id,
        public string $type,
        public ?string $objectId,
        public bool $livemode,
    ) {}
}
