<?php

declare(strict_types=1);

namespace App\Jobs;

use Carbon\CarbonInterface;
use Illuminate\Bus\Queueable;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Bus\Dispatchable;
use Illuminate\Queue\InteractsWithQueue;
use Illuminate\Queue\SerializesModels;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Log;

final class PrunePiiDictionaries implements ShouldQueue
{
    use Dispatchable, InteractsWithQueue, Queueable, SerializesModels;

    private const CHUNK_SIZE = 500;

    public function handle(): void
    {
        $cutoff = now();
        $deletedTurns = $this->prune('pii_dictionary_turns', 'turn_id', $cutoff);
        $deletedScopes = $this->prune('pii_dictionary_scopes', 'chat_id', $cutoff);

        if ($deletedTurns + $deletedScopes > 0) {
            Log::info('Pruned expired PII dictionaries.', [
                'turns' => $deletedTurns,
                'scopes' => $deletedScopes,
                'cutoff' => $cutoff->toDateTimeString(),
            ]);
        }
    }

    private function prune(string $table, string $key, CarbonInterface $cutoff): int
    {
        $deleted = 0;

        DB::table($table)
            ->where('expires_at', '<=', $cutoff)
            ->select([$key])
            ->chunkById(self::CHUNK_SIZE, function (Collection $rows) use ($table, $key, $cutoff, &$deleted): void {
                $deleted += DB::table($table)
                    ->whereIn($key, $rows->pluck($key)->all())
                    ->where('expires_at', '<=', $cutoff)
                    ->delete();
            }, $key);

        return $deleted;
    }
}
