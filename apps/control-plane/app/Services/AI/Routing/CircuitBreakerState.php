<?php

declare(strict_types=1);

namespace App\Services\AI\Routing;

final readonly class CircuitBreakerState
{
    public function __construct(
        public bool $open,
        public string $provider,
        public string $canonicalModel,
        public int $consecutiveTransientFailures,
        public float $recentSuccessRate,
        public int $sampleCount1h,
        public ?string $lastFailureAt,
        public ?string $lastSuccessAt,
    ) {}
}
