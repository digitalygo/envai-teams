<?php

declare(strict_types=1);

namespace App\Services\Billing\Internal;

use App\Models\AiInvocation;
use App\Services\Billing\Data\ReservationContext;
use App\Services\Billing\Data\ReservationSource;

final readonly class BoundInvocation
{
    public function __construct(
        public AiInvocation $invocation,
        public ReservationContext $context,
        public ReservationSource $source,
    ) {}
}
