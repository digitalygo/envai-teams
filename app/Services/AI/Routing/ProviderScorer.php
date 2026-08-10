<?php

declare(strict_types=1);

namespace App\Services\AI\Routing;

final class ProviderScorer
{
    private const float PRIOR_ALPHA = 19.0;

    private const float PRIOR_BETA = 1.0;

    private const float MINIMUM_SAMPLE_THRESHOLD = 10;

    private const float RECENT_WEIGHT = 0.65;

    private const float HISTORICAL_WEIGHT = 0.35;

    private const int FAILURE_LATENCY_PENALTY_MS = 3_000;

    private const int LATENCY_NORMALIZER_MS = 10_000;

    private const float EXPLORATION_BONUS = 0.05;

    /**
     * @param  array{success_count: int, failure_count: int, sample_count: int, recent_latency_ms: float|null, total_successes: int, total_failures: int}  $metrics
     */
    public function computeScore(array $metrics): float
    {
        $sampleCount = $metrics['sample_count'];
        $successCount = $metrics['success_count'];
        $failureCount = $metrics['failure_count'];
        $totalSuccesses = $metrics['total_successes'] ?? $successCount;
        $totalFailures = $metrics['total_failures'] ?? $failureCount;

        $historicalTotal = $totalSuccesses + $totalFailures;
        $historicalSuccessRate = ($totalSuccesses + self::PRIOR_ALPHA)
            / max($historicalTotal + self::PRIOR_ALPHA + self::PRIOR_BETA, 1);

        $recentWeight = min($sampleCount / self::MINIMUM_SAMPLE_THRESHOLD, 1.0);
        $rawRecentRate = $sampleCount > 0
            ? $successCount / $sampleCount
            : $historicalSuccessRate;
        $recentSuccessRate = $recentWeight * $rawRecentRate + (1.0 - $recentWeight) * $historicalSuccessRate;

        $reliability = self::RECENT_WEIGHT * $recentSuccessRate + self::HISTORICAL_WEIGHT * $historicalSuccessRate;
        $reliability = max($reliability, 0.001);

        $recentLatencyMs = $metrics['recent_latency_ms'] ?? 10_000.0;

        $effectiveLatencyMs = $recentLatencyMs + self::FAILURE_LATENCY_PENALTY_MS * (1.0 / $reliability - 1.0);

        $score = $reliability / (1.0 + $effectiveLatencyMs / self::LATENCY_NORMALIZER_MS);

        $explorationBonus = self::EXPLORATION_BONUS / (1.0 + $sampleCount);

        return $score + $explorationBonus;
    }
}
