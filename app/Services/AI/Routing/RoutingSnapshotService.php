<?php

declare(strict_types=1);

namespace App\Services\AI\Routing;

use App\Models\ImageGenerationAttemptRecord;
use App\Services\AI\Enums\GenerationStatus;
use Illuminate\Support\Facades\Cache;

final class RoutingSnapshotService
{
    private const int CACHE_TTL_SECONDS = 120;

    private const string CACHE_KEY_PREFIX = 'routing:snapshot:';

    /**
     * @param  list<string>  $canonicalModels
     */
    public function warmForModels(array $canonicalModels): void
    {
        foreach ($canonicalModels as $canonical) {
            $this->computeAndCache($canonical);
        }
    }

    public function warmAll(): void
    {
        $canonicalModels = ImageGenerationAttemptRecord::query()
            ->select('canonical_model')
            ->distinct()
            ->pluck('canonical_model')
            ->toArray();

        $this->warmForModels($canonicalModels);
    }

    /**
     * @return array<string, array{success_count: int, failure_count: int, sample_count: int, recent_latency_ms: float|null, last_success_at: string|null, last_failure_at: string|null, consecutive_transient_failures: int, total_successes: int, total_failures: int}>
     */
    public function getSnapshot(string $canonicalModel): array
    {
        $key = self::CACHE_KEY_PREFIX.$canonicalModel;

        $cached = Cache::get($key);
        if (is_array($cached)) {
            return $cached;
        }

        return $this->computeAndCache($canonicalModel);
    }

    /**
     * @return array<string, array{success_count: int, failure_count: int, sample_count: int, recent_latency_ms: float|null, last_success_at: string|null, last_failure_at: string|null, consecutive_transient_failures: int, total_successes: int, total_failures: int}>
     */
    private function computeAndCache(string $canonicalModel): array
    {
        $oneHourAgo = now()->subHour();
        $healthCodes = ProviderHealthFailureCodes::PROVIDER_HEALTH_CODES;
        $healthPlaceholders = implode(',', array_fill(0, count($healthCodes), '?'));
        $fourXxCodes = ProviderHealthFailureCodes::PROVIDER_4XX_CODES;
        $fourXxPlaceholders = implode(',', array_fill(0, count($fourXxCodes), '?'));

        $recentSuccesses = ImageGenerationAttemptRecord::query()
            ->selectRaw('provider, COUNT(*) as count, AVG(latency_ms) as avg_latency_ms, MAX(completed_at) as last_completed')
            ->where('canonical_model', $canonicalModel)
            ->where('completed_at', '>=', $oneHourAgo)
            ->where('status', GenerationStatus::Succeeded->value)
            ->groupBy('provider')
            ->get()
            ->keyBy('provider');

        $recentHealthFailures = ImageGenerationAttemptRecord::query()
            ->selectRaw('provider, COUNT(*) as count, MAX(completed_at) as last_completed')
            ->where('canonical_model', $canonicalModel)
            ->where('completed_at', '>=', $oneHourAgo)
            ->where('status', GenerationStatus::Failed->value)
            ->whereRaw("error_payload->>'code' IN ({$healthPlaceholders})", $healthCodes)
            ->groupBy('provider')
            ->get()
            ->keyBy('provider');

        $recent4xxFailures = ImageGenerationAttemptRecord::query()
            ->selectRaw('provider, COUNT(*) as count')
            ->where('canonical_model', $canonicalModel)
            ->where('completed_at', '>=', $oneHourAgo)
            ->where('status', GenerationStatus::Failed->value)
            ->whereRaw("error_payload->>'code' IN ({$fourXxPlaceholders})", $fourXxCodes)
            ->groupBy('provider')
            ->get()
            ->keyBy('provider');

        $recentTotals = ImageGenerationAttemptRecord::query()
            ->selectRaw('provider, COUNT(*) as count')
            ->where('canonical_model', $canonicalModel)
            ->where('completed_at', '>=', $oneHourAgo)
            ->groupBy('provider')
            ->pluck('count', 'provider');

        $allSuccesses = ImageGenerationAttemptRecord::query()
            ->selectRaw('provider, COUNT(*) as count')
            ->where('canonical_model', $canonicalModel)
            ->where('status', GenerationStatus::Succeeded->value)
            ->whereNotNull('completed_at')
            ->groupBy('provider')
            ->pluck('count', 'provider');

        $allHealthFailures = ImageGenerationAttemptRecord::query()
            ->selectRaw('provider, COUNT(*) as count')
            ->where('canonical_model', $canonicalModel)
            ->where('status', GenerationStatus::Failed->value)
            ->whereNotNull('completed_at')
            ->whereRaw("error_payload->>'code' IN ({$healthPlaceholders})", $healthCodes)
            ->groupBy('provider')
            ->pluck('count', 'provider');

        $all4xxFailures = ImageGenerationAttemptRecord::query()
            ->selectRaw('provider, COUNT(*) as count')
            ->where('canonical_model', $canonicalModel)
            ->where('status', GenerationStatus::Failed->value)
            ->whereNotNull('completed_at')
            ->whereRaw("error_payload->>'code' IN ({$fourXxPlaceholders})", $fourXxCodes)
            ->groupBy('provider')
            ->pluck('count', 'provider');

        $allTotals = ImageGenerationAttemptRecord::query()
            ->selectRaw('provider, COUNT(*) as count')
            ->where('canonical_model', $canonicalModel)
            ->whereNotNull('completed_at')
            ->groupBy('provider')
            ->pluck('count', 'provider');

        $allProviders = ImageGenerationAttemptRecord::query()
            ->select('provider')
            ->where('canonical_model', $canonicalModel)
            ->whereNotNull('completed_at')
            ->distinct()
            ->pluck('provider')
            ->toArray();

        $providerKeys = collect([
            ...$recentSuccesses->keys(),
            ...$recentHealthFailures->keys(),
            ...$recent4xxFailures->keys(),
            ...$allSuccesses->keys(),
            ...$allHealthFailures->keys(),
            ...$all4xxFailures->keys(),
            ...$allProviders,
        ])->unique()->all();

        $snapshot = [];

        foreach ($providerKeys as $providerKey) {
            $successRow = $recentSuccesses->get($providerKey);
            $failureRow = $recentHealthFailures->get($providerKey);
            $fourXxRow = $recent4xxFailures->get($providerKey);

            $successCount = (int) ($successRow?->count ?? 0);
            $failureCount = (int) ($failureRow?->count ?? 0);

            $recent4xxCount = (int) ($fourXxRow->count ?? 0);
            $recentTotal = (int) ($recentTotals->get($providerKey) ?? 0);
            $recent4xxRatio = $recentTotal > 0 ? $recent4xxCount / $recentTotal : 0.0;

            if ($recent4xxRatio > ProviderHealthFailureCodes::PROVIDER_4XX_RATIO_THRESHOLD) {
                $failureCount += $recent4xxCount;
            }

            $avgLatency = $successRow?->avg_latency_ms;
            $recentLatencyMs = $avgLatency !== null ? (float) $avgLatency : null;

            $lastSuccessRaw = $successRow?->last_completed;
            $lastFailureRaw = $failureRow?->last_completed;

            $lastSuccessAt = $lastSuccessRaw !== null
                ? (string) $lastSuccessRaw
                : null;

            $lastFailureAt = $lastFailureRaw !== null
                ? (string) $lastFailureRaw
                : null;

            $consecutiveFailures = $this->countConsecutiveTransientFailures($canonicalModel, $providerKey);

            $totalSuccesses = (int) ($allSuccesses->get($providerKey) ?? 0);
            $totalFailures = (int) ($allHealthFailures->get($providerKey) ?? 0);

            $all4xxCount = (int) ($all4xxFailures->get($providerKey) ?? 0);
            $allTotal = (int) ($allTotals->get($providerKey) ?? 0);
            $all4xxRatio = $allTotal > 0 ? $all4xxCount / $allTotal : 0.0;

            if ($all4xxRatio > ProviderHealthFailureCodes::PROVIDER_4XX_RATIO_THRESHOLD) {
                $totalFailures += $all4xxCount;
            }

            $snapshot[(string) $providerKey] = [
                'success_count' => $successCount,
                'failure_count' => $failureCount,
                'sample_count' => $successCount + $failureCount,
                'recent_latency_ms' => $recentLatencyMs,
                'last_success_at' => $lastSuccessAt,
                'last_failure_at' => $lastFailureAt,
                'consecutive_transient_failures' => $consecutiveFailures,
                'total_successes' => $totalSuccesses,
                'total_failures' => $totalFailures,
            ];
        }

        $key = self::CACHE_KEY_PREFIX.$canonicalModel;
        Cache::put($key, $snapshot, self::CACHE_TTL_SECONDS);

        return $snapshot;
    }

    private function countConsecutiveTransientFailures(string $canonicalModel, string $provider): int
    {
        $attempts = ImageGenerationAttemptRecord::query()
            ->where('canonical_model', $canonicalModel)
            ->where('provider', $provider)
            ->orderByDesc('completed_at')
            ->limit(20)
            ->get();

        $count = 0;
        foreach ($attempts as $attempt) {
            if ($attempt->status !== GenerationStatus::Failed) {
                break;
            }

            if ($attempt->completed_at === null) {
                break;
            }

            $code = $attempt->error_payload['code'] ?? null;
            if (! ProviderHealthFailureCodes::isProviderHealthFailure($code)) {
                continue;
            }

            $count++;
        }

        return $count;
    }
}
