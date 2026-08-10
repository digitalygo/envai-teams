<?php

declare(strict_types=1);

namespace App\Services\AI\Routing;

final readonly class ProviderScoreData
{
    public function __construct(
        public string $provider,
        public string $canonicalModel,
        public float $score,
        public int $sampleCount1h,
        public int $successCount1h,
        public int $failureCount1h,
        public float $recentSuccessRate,
        public ?float $recentLatencyMs,
        public float $historicalSuccessRate,
        public int $consecutiveTransientFailures,
        public string $breakerState,
        public ?string $lastSuccessAt,
        public ?string $lastFailureAt,
    ) {}
}
