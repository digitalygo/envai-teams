<?php

declare(strict_types=1);

namespace App\Jobs;

use Illuminate\Bus\Queueable;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Bus\Dispatchable;
use Illuminate\Queue\InteractsWithQueue;
use Illuminate\Queue\SerializesModels;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Log;

final class PruneChatContexts implements ShouldQueue
{
    use Dispatchable, InteractsWithQueue, Queueable, SerializesModels;

    private const CHUNK_SIZE = 500;

    public function handle(): void
    {
        $cutoff = now()->subDays((int) config('envai.chats.context_retention_days'));
        $deleted = 0;

        DB::table('chat_contexts')
            ->where('updated_at', '<', $cutoff)
            ->chunkById(self::CHUNK_SIZE, function (Collection $rows) use (&$deleted): void {
                $deleted += DB::table('chat_contexts')
                    ->whereIn('chat_id', $rows->pluck('chat_id'))
                    ->delete();
            }, 'chat_id');

        if ($deleted > 0) {
            Log::info('Pruned chat contexts past the retention window.', [
                'deleted' => $deleted,
                'cutoff' => $cutoff->toDateTimeString(),
            ]);
        }
    }
}
