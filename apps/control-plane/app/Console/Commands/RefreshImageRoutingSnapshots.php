<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Models\ImageGenerationAttemptRecord;
use App\Services\AI\Routing\ProviderScorer;
use App\Services\AI\Routing\RoutingSnapshotService;
use Illuminate\Console\Command;

final class RefreshImageRoutingSnapshots extends Command
{
    protected $signature = 'envai:refresh-image-routing-snapshots
                            {--show-scores : Display refreshed provider scores after recomputing snapshots}';

    protected $description = 'Recompute and cache per-model provider routing metrics.';

    public function handle(RoutingSnapshotService $snapshotService, ProviderScorer $scorer): int
    {
        $snapshotService->warmAll();

        if ($this->option('show-scores')) {
            $this->displayScores($snapshotService, $scorer);
        }

        return self::SUCCESS;
    }

    private function displayScores(RoutingSnapshotService $snapshotService, ProviderScorer $scorer): void
    {
        $canonicalModels = ImageGenerationAttemptRecord::query()
            ->select('canonical_model')
            ->distinct()
            ->pluck('canonical_model')
            ->toArray();

        if ($canonicalModels === []) {
            $this->warn('No routing snapshots found. Ensure attempt records exist.');

            return;
        }

        foreach ($canonicalModels as $canonicalModel) {
            $snapshot = $snapshotService->getSnapshot($canonicalModel);

            if ($snapshot === []) {
                continue;
            }

            $this->info("Model: {$canonicalModel}");

            $rows = [];
            foreach ($snapshot as $provider => $metrics) {
                $score = $scorer->computeScore($metrics);
                $rows[] = [
                    $provider,
                    number_format($score, 4),
                    (string) $metrics['success_count'],
                    (string) $metrics['failure_count'],
                    $metrics['recent_latency_ms'] !== null
                        ? number_format($metrics['recent_latency_ms'], 1).'ms'
                        : 'N/A',
                ];
            }

            usort($rows, fn (array $a, array $b): int => $b[1] <=> $a[1]);

            $this->table(
                ['Provider', 'Score', 'Successes', 'Failures', 'Latency'],
                $rows,
            );

            $this->newLine();
        }
    }
}
